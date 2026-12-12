package platform

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

// System health (decision 0079): how Writ is running, for platform
// administrators. Counts and words only: never a job's arguments or
// errors, never a key, never an address.

// The mail provider's limits: Amazon SES reviews, then pauses, an
// account at about these rates. The web app shows the same.
const (
	bounceLimit    = 0.05
	complaintLimit = 0.001
)

// purgeOverdue is how long without a retention run finishing well before
// the panel warns: a day and a half, so one missed daily run shows.
const purgeOverdue = 36 * time.Hour

// purgeRunsShown is how many of the purge's latest runs the panel lists.
const purgeRunsShown = 10

// emailWorkspacesShown is how many workspaces the email health lists.
const emailWorkspacesShown = 5

// redisTimeout bounds the live check of Redis.
const redisTimeout = 2 * time.Second

// ProviderMode is how this API is set up for one provider: a name the
// spec lists and a word such as "graph", "stand-in" or "off".
type ProviderMode struct {
	Name oapi.AdminProviderName
	Mode string
}

// System is what the API knows of its own setup.
type System struct {
	// Providers are the API's own, in the order shown.
	Providers []ProviderMode
	// Redis checks that Redis answers, or is nil without REDIS_URL.
	Redis func(ctx context.Context) error
	// Jobs retries and cancels jobs, or is nil: both are then 503.
	Jobs jobs.Controller
}

// WithSystem sets what the system health shows of the API and how it
// retries and cancels jobs.
func (h *Handler) WithSystem(s System) *Handler {
	h.system = s
	return h
}

// GetAdminSystem says how Writ is running.
func (h *Handler) GetAdminSystem(ctx context.Context, _ oapi.GetAdminSystemRequestObject) (oapi.GetAdminSystemResponseObject, error) {
	now := h.now()
	out := oapi.AdminSystem{
		Checks:    oapi.AdminSystemChecks{Database: oapi.AdminSystemChecksDatabaseOk, Redis: oapi.AdminSystemChecksRedisOff, Worker: oapi.AdminSystemChecksWorkerNotRunning},
		Providers: []oapi.AdminProvider{},
	}
	for _, p := range h.system.Providers {
		out.Providers = append(out.Providers, oapi.AdminProvider{Name: p.Name, Source: oapi.AdminProviderSourceApi, Mode: p.Mode})
	}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		counts, err := jobs.PlatformCounts(ctx, tx, now.Add(-24*time.Hour), now.Add(-week))
		if err != nil {
			return err
		}
		out.Jobs = jobCounts(counts)
		modes, err := jobs.WorkerModes(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range modes {
			out.Providers = append(out.Providers, oapi.AdminProvider{Name: oapi.AdminProviderName(m.Name), Source: oapi.AdminProviderSourceWorker, Mode: m.Mode})
			started := m.StartedAt.UTC()
			out.WorkerStartedAt = &started
		}
		running, err := jobs.WorkerRunning(ctx, tx)
		if err != nil {
			return err
		}
		if running {
			out.Checks.Worker = oapi.AdminSystemChecksWorkerRunning
		}
		sent, err := messaging.EmailHealth(ctx, tx, now.Add(-30*24*time.Hour), now.Add(-week))
		if err != nil {
			return err
		}
		out.Email = emailHealth(sent)
		runs, err := purge.PlatformRuns(ctx, tx, purgeRunsShown)
		if err != nil {
			return err
		}
		last, err := purge.LastSucceeded(ctx, tx)
		if err != nil {
			return err
		}
		out.Purge = purgeHealth(runs, last, now)
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.GetAdminSystem403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: system health: %w", err)
	}
	if h.system.Redis != nil {
		out.Checks.Redis = oapi.AdminSystemChecksRedisOk
		checkCtx, cancel := context.WithTimeout(ctx, redisTimeout)
		if err := h.system.Redis(checkCtx); err != nil {
			out.Checks.Redis = oapi.AdminSystemChecksRedisFailed
		}
		cancel()
	}
	return oapi.GetAdminSystem200JSONResponse(out), nil
}

// jobState is River's word for a state as the API words it.
var jobState = map[string]oapi.AdminJobState{
	jobs.StateAvailable: oapi.AdminJobStateWaiting,
	jobs.StateScheduled: oapi.AdminJobStateScheduled,
	jobs.StateRunning:   oapi.AdminJobStateRunning,
	jobs.StateRetryable: oapi.AdminJobStateRetrying,
	jobs.StatePending:   oapi.AdminJobStatePending,
	jobs.StateCompleted: oapi.AdminJobStateCompleted,
	jobs.StateDiscarded: oapi.AdminJobStateFailed,
	jobs.StateCancelled: oapi.AdminJobStateCancelled,
}

// riverState is the other way.
func riverState(s oapi.AdminJobState) (string, bool) {
	for river, api := range jobState {
		if api == s {
			return river, true
		}
	}
	return "", false
}

// stateOrder is the order the panel shows states in.
var stateOrder = []oapi.AdminJobState{
	oapi.AdminJobStateWaiting, oapi.AdminJobStateScheduled, oapi.AdminJobStateRunning, oapi.AdminJobStateRetrying,
	oapi.AdminJobStatePending, oapi.AdminJobStateFailed, oapi.AdminJobStateCancelled, oapi.AdminJobStateCompleted,
}

// jobCounts adds the rows up by state, every state listed, and by kind,
// sorted by kind.
func jobCounts(rows []jobs.KindCount) oapi.AdminJobCounts {
	byState := map[oapi.AdminJobState]*oapi.AdminJobStateCount{}
	for _, s := range stateOrder {
		byState[s] = &oapi.AdminJobStateCount{State: s}
	}
	byKind := map[string]*oapi.AdminJobKindCount{}
	for _, r := range rows {
		state, ok := jobState[r.State]
		if !ok {
			continue
		}
		byState[state].Count += r.Jobs
		if jobs.Finished(r.State) {
			byState[state].LastDay += r.LastDay
		}
		k := byKind[r.Kind]
		if k == nil {
			k = &oapi.AdminJobKindCount{Kind: r.Kind}
			byKind[r.Kind] = k
		}
		switch r.State {
		case jobs.StateCompleted:
			k.CompletedWeek += r.Jobs
			k.CompletedDay += r.LastDay
		case jobs.StateDiscarded:
			k.FailedWeek += r.Jobs
			k.FailedDay += r.LastDay
		case jobs.StateCancelled:
		default:
			k.Waiting += r.Jobs
		}
	}
	out := oapi.AdminJobCounts{ByState: make([]oapi.AdminJobStateCount, len(stateOrder)), ByKind: []oapi.AdminJobKindCount{}}
	for i, s := range stateOrder {
		out.ByState[i] = *byState[s]
	}
	for _, k := range byKind {
		out.ByKind = append(out.ByKind, *k)
	}
	slices.SortFunc(out.ByKind, func(a, b oapi.AdminJobKindCount) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

// emailHealth totals every workspace's sends and picks those nearest the
// provider's limits: each workspace's bounce and complaint rates as a
// share of their limit, the larger of the two, highest first.
func emailHealth(rows []messaging.WorkspaceEmail) oapi.AdminEmailHealth {
	out := oapi.AdminEmailHealth{Workspaces: []oapi.AdminEmailWorkspace{}}
	type scored struct {
		row   messaging.WorkspaceEmail
		score float64
	}
	var near []scored
	for _, r := range rows {
		out.Month.Sent += r.Month.Sent
		out.Month.Bounced += r.Month.Bounced
		out.Month.Complained += r.Month.Complained
		out.Week.Sent += r.Week.Sent
		out.Week.Bounced += r.Week.Bounced
		out.Week.Complained += r.Week.Complained
		if s := limitShare(r.Month); s > 0 {
			near = append(near, scored{r, s})
		}
	}
	slices.SortStableFunc(near, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.row.Month.Sent, a.row.Month.Sent))
	})
	for _, n := range near[:min(len(near), emailWorkspacesShown)] {
		out.Workspaces = append(out.Workspaces, oapi.AdminEmailWorkspace{
			Workspace: oapi.AdminJobWorkspace{Id: n.row.TenantID, Name: n.row.TenantName},
			Month:     oapi.AdminEmailCounts{Sent: n.row.Month.Sent, Bounced: n.row.Month.Bounced, Complained: n.row.Month.Complained},
		})
	}
	return out
}

// limitShare is how near c is to the provider's limits: 1 at either.
func limitShare(c messaging.EmailCounts) float64 {
	if c.Sent == 0 {
		return 0
	}
	sent := float64(c.Sent)
	return max(float64(c.Bounced)/sent/bounceLimit, float64(c.Complained)/sent/complaintLimit)
}

func purgeHealth(runs []purge.Run, last *time.Time, now time.Time) oapi.AdminPurge {
	out := oapi.AdminPurge{Runs: make([]oapi.AdminPurgeRun, len(runs))}
	if last != nil {
		at := last.UTC()
		out.LastSucceededAt = &at
	}
	out.Overdue = last == nil || now.Sub(*last) > purgeOverdue
	for i, r := range runs {
		run := oapi.AdminPurgeRun{Id: r.ID, StartedAt: r.StartedAt.UTC(), Outcome: oapi.AdminPurgeRunOutcome(r.Outcome), Counts: r.Counts}
		if r.FinishedAt != nil {
			at := r.FinishedAt.UTC()
			run.FinishedAt = &at
		}
		if run.Counts == nil {
			run.Counts = map[string]int64{}
		}
		out.Runs[i] = run
	}
	return out
}

// ListAdminJobs returns one page of jobs in a state, newest first.
func (h *Handler) ListAdminJobs(ctx context.Context, req oapi.ListAdminJobsRequestObject) (oapi.ListAdminJobsResponseObject, error) {
	p := req.Params
	bad := func(d ...oapi.ErrorDetail) oapi.ListAdminJobsResponseObject {
		return oapi.ListAdminJobs400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request is malformed.", d...))}
	}
	limit := DefaultPageSize
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return bad(apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")), nil
		}
	}
	states := []string{jobs.StateDiscarded, jobs.StateRetryable}
	if p.State != nil {
		s, ok := riverState(*p.State)
		if !ok {
			return bad(apierror.Detail("state", apierror.DetailInvalid, "The parameter is missing or invalid.")), nil
		}
		states = []string{s}
	}
	var before int64
	if p.Cursor != nil && *p.Cursor != "" {
		id, err := decodeJobCursor(*p.Cursor)
		if err != nil {
			return oapi.ListAdminJobs400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
		}
		before = id
	}

	out := oapi.AdminJobPage{Data: []oapi.AdminJob{}}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		rows, err := jobs.PlatformList(ctx, tx, states, before, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next := encodeJobCursor(rows[limit-1].ID)
			out.Page.NextCursor = &next
		}
		for _, r := range rows {
			j := oapi.AdminJob{
				Id: r.ID, Kind: r.Kind, State: jobState[r.State], Attempt: r.Attempt, MaxAttempts: r.MaxAttempts,
				CreatedAt: r.CreatedAt.UTC(), AttemptedAt: utc(r.AttemptedAt), ScheduledAt: r.ScheduledAt.UTC(), FinalizedAt: utc(r.FinalizedAt),
			}
			if r.TenantID != uuid.Nil {
				j.Workspace = &oapi.AdminJobWorkspace{Id: r.TenantID, Name: r.TenantName}
			}
			out.Data = append(out.Data, j)
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.ListAdminJobs403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: listing jobs: %w", err)
	}
	return oapi.ListAdminJobs200JSONResponse(out), nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// A job cursor is the id of the last job on the previous page.
func encodeJobCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString(binary.BigEndian.AppendUint64(nil, uint64(id))) //nolint:gosec // job ids are positive
}

func decodeJobCursor(cursor string) (int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != 8 {
		return 0, errors.New("platform: not a cursor")
	}
	id := int64(binary.BigEndian.Uint64(raw)) //nolint:gosec // checked below
	if id < 1 {
		return 0, errors.New("platform: not a cursor")
	}
	return id, nil
}

// RetryAdminJob runs a failed, cancelled or retrying job again now.
func (h *Handler) RetryAdminJob(ctx context.Context, req oapi.RetryAdminJobRequestObject) (oapi.RetryAdminJobResponseObject, error) {
	o := h.changeJob(ctx, req.JobId, adminlog.JobRetried)
	switch {
	case o.forbidden != nil:
		return oapi.RetryAdminJob403JSONResponse{ForbiddenJSONResponse: *o.forbidden}, nil
	case o.notFound != nil:
		return oapi.RetryAdminJob404JSONResponse{NotFoundJSONResponse: *o.notFound}, nil
	case o.conflict != nil:
		return oapi.RetryAdminJob409JSONResponse{ConflictJSONResponse: *o.conflict}, nil
	case o.unavailable != nil:
		return oapi.RetryAdminJob503JSONResponse{ServiceUnavailableJSONResponse: *o.unavailable}, nil
	case o.err != nil:
		return nil, o.err
	}
	return oapi.RetryAdminJob204Response{}, nil
}

// CancelAdminJob cancels a job still waiting to run.
func (h *Handler) CancelAdminJob(ctx context.Context, req oapi.CancelAdminJobRequestObject) (oapi.CancelAdminJobResponseObject, error) {
	o := h.changeJob(ctx, req.JobId, adminlog.JobCancelled)
	switch {
	case o.forbidden != nil:
		return oapi.CancelAdminJob403JSONResponse{ForbiddenJSONResponse: *o.forbidden}, nil
	case o.notFound != nil:
		return oapi.CancelAdminJob404JSONResponse{NotFoundJSONResponse: *o.notFound}, nil
	case o.conflict != nil:
		return oapi.CancelAdminJob409JSONResponse{ConflictJSONResponse: *o.conflict}, nil
	case o.unavailable != nil:
		return oapi.CancelAdminJob503JSONResponse{ServiceUnavailableJSONResponse: *o.unavailable}, nil
	case o.err != nil:
		return nil, o.err
	}
	return oapi.CancelAdminJob204Response{}, nil
}

// changeJob retries or cancels job id, as action says, and records it,
// in one transaction: River's own client changes the job, under the lock
// the check took. No confirmation is asked: both are undone as easily.
func (h *Handler) changeJob(ctx context.Context, id int64, action adminlog.Action) outcome {
	if h.system.Jobs == nil {
		return unavailableOutcome(ctx, apierror.ServiceUnavailable, "This server cannot change background jobs.")
	}
	var refused *outcome
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		job, err := jobs.PlatformJob(ctx, tx, id)
		if err != nil {
			return err
		}
		if action == adminlog.JobRetried {
			if !jobs.Retryable(job.State) {
				o := conflictOutcome(ctx, apierror.Conflict, "Only a failed, cancelled or retrying job can be run again.")
				refused = &o
				return nil
			}
			_, err = h.system.Jobs.JobRetryTx(ctx, tx, id)
		} else {
			if !jobs.Cancellable(job.State) {
				o := conflictOutcome(ctx, apierror.Conflict, "Only a job still waiting to run can be cancelled.")
				refused = &o
				return nil
			}
			_, err = h.system.Jobs.JobCancelTx(ctx, tx, id)
		}
		if err != nil {
			return fmt.Errorf("platform: changing job %d: %w", id, err)
		}
		return adminlog.Record(ctx, tx, adminlog.Event{
			Action: action, Target: adminlog.TargetJob, TenantID: job.TenantID,
			Metadata: map[string]any{"job_id": job.ID, "kind": job.Kind, "state": string(jobState[job.State])},
		})
	})
	switch {
	case errors.Is(err, errForbidden):
		return forbiddenOutcome(ctx)
	case errors.Is(err, jobs.ErrNoSuchJob):
		return notFoundOutcome(ctx)
	case err != nil:
		return outcome{err: err}
	case refused != nil:
		return *refused
	}
	return outcome{}
}
