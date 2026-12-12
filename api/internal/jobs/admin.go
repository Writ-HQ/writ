package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/rivertype"
)

// The admin panel's view of background jobs (decision 0078). River's
// tables sit outside row-level security, so each read goes through a
// database function that checks the caller is a platform administrator.
// None returns a job's arguments or errors: they may hold what a
// workspace wrote.

// ErrNoSuchJob is a job id River does not have.
var ErrNoSuchJob = errors.New("jobs: no such job")

// River's job states, as River stores them.
const (
	StateAvailable = "available"
	StateScheduled = "scheduled"
	StateRunning   = "running"
	StateRetryable = "retryable"
	StatePending   = "pending"
	StateCompleted = "completed"
	StateDiscarded = "discarded"
	StateCancelled = "cancelled"
)

// Finished reports whether a job in state will not run again by itself.
func Finished(state string) bool {
	return state == StateCompleted || state == StateDiscarded || state == StateCancelled
}

// Retryable reports whether an administrator may run a job in state again
// now: one that failed, was cancelled, or waits to retry.
func Retryable(state string) bool {
	return state == StateDiscarded || state == StateCancelled || state == StateRetryable
}

// Cancellable reports whether an administrator may cancel a job in
// state: one still waiting to run. A running job is left to finish.
func Cancellable(state string) bool {
	return state == StateAvailable || state == StateScheduled || state == StateRetryable || state == StatePending
}

// KindCount is how many jobs of one kind are in one state: all of them
// for a state still to finish, those finished in the last week for the
// others, with LastDay those finished in the last day.
type KindCount struct {
	Kind    string
	State   string
	Jobs    int64
	LastDay int64
}

// PlatformCounts counts jobs by kind and state. day and week are the
// starts of the last day and week.
func PlatformCounts(ctx context.Context, tx pgx.Tx, day, week time.Time) ([]KindCount, error) {
	rows, err := tx.Query(ctx, "SELECT kind, state, jobs, last_day FROM platform_job_counts($1, $2)", day, week)
	if err != nil {
		return nil, fmt.Errorf("jobs: counting: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (KindCount, error) {
		var c KindCount
		return c, r.Scan(&c.Kind, &c.State, &c.Jobs, &c.LastDay)
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: counting: %w", err)
	}
	return out, nil
}

// Job is one job as the admin panel lists it.
type Job struct {
	ID          int64
	Kind        string
	State       string
	Attempt     int
	MaxAttempts int
	// TenantID and TenantName are the workspace the job's arguments
	// name, or uuid.Nil and "" when none.
	TenantID    uuid.UUID
	TenantName  string
	CreatedAt   time.Time
	AttemptedAt *time.Time
	ScheduledAt time.Time
	FinalizedAt *time.Time
}

// PlatformList returns up to limit jobs in states (River's words), newest
// first, older than before when it is not 0.
func PlatformList(ctx context.Context, tx pgx.Tx, states []string, before int64, limit int) ([]Job, error) {
	var beforeArg *int64
	if before > 0 {
		beforeArg = &before
	}
	rows, err := tx.Query(ctx,
		`SELECT id, kind, state, attempt, max_attempts, tenant_id, coalesce(tenant_name, ''), created_at, attempted_at, scheduled_at, finalized_at
		FROM platform_jobs($1, $2, $3)`, states, beforeArg, limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: listing: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Job, error) {
		var j Job
		var tenant uuid.NullUUID
		err := r.Scan(&j.ID, &j.Kind, &j.State, &j.Attempt, &j.MaxAttempts, &tenant, &j.TenantName,
			&j.CreatedAt, &j.AttemptedAt, &j.ScheduledAt, &j.FinalizedAt)
		j.TenantID = tenant.UUID
		return j, err
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: listing: %w", err)
	}
	return out, nil
}

// Target is a job an administrator is about to retry or cancel, locked
// until tx ends.
type Target struct {
	ID       int64
	Kind     string
	State    string
	TenantID uuid.UUID
}

// PlatformJob finds and locks one job. ErrNoSuchJob when there is none.
func PlatformJob(ctx context.Context, tx pgx.Tx, id int64) (Target, error) {
	var t Target
	var tenant uuid.NullUUID
	err := tx.QueryRow(ctx, "SELECT id, kind, state, tenant_id FROM platform_job($1)", id).Scan(&t.ID, &t.Kind, &t.State, &tenant)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return t, ErrNoSuchJob
	case err != nil:
		return t, fmt.Errorf("jobs: finding job %d: %w", id, err)
	}
	t.TenantID = tenant.UUID
	return t, nil
}

// Controller retries and cancels jobs: River's client, which owns what
// each means.
type Controller interface {
	JobRetryTx(ctx context.Context, tx pgx.Tx, id int64) (*rivertype.JobRow, error)
	JobCancelTx(ctx context.Context, tx pgx.Tx, id int64) (*rivertype.JobRow, error)
}

// The names the worker records its setup under, each with a short word
// such as "ses", "stand-in" or "off".
const (
	ModeEmail          = "email"
	ModeMeta           = "meta"
	ModeMalwareScan    = "malware_scanning"
	ModeInboundEmail   = "inbound_email"
	ModeErrorReporting = "error_reporting"
)

// RecordWorkerModes replaces what the worker said it was set up with. The
// worker calls it when it starts; the API cannot see its environment.
func RecordWorkerModes(ctx context.Context, pool *pgxpool.Pool, modes map[string]string) error {
	encoded, err := json.Marshal(modes)
	if err != nil {
		return fmt.Errorf("jobs: encoding the worker's modes: %w", err)
	}
	if _, err := pool.Exec(ctx, "SELECT record_worker_modes($1)", encoded); err != nil {
		return fmt.Errorf("jobs: recording the worker's modes: %w", err)
	}
	return nil
}

// WorkerMode is one thing the worker said it was set up with.
type WorkerMode struct {
	Name      string
	Mode      string
	StartedAt time.Time
}

// WorkerModes returns what the worker last recorded, by name. tx must
// come from database.WithUser for a platform administrator: row-level
// security shows anyone else nothing.
func WorkerModes(ctx context.Context, tx pgx.Tx) ([]WorkerMode, error) {
	rows, err := tx.Query(ctx, "SELECT name, mode, started_at FROM worker_modes ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("jobs: reading the worker's modes: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (WorkerMode, error) {
		var m WorkerMode
		return m, r.Scan(&m.Name, &m.Mode, &m.StartedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: reading the worker's modes: %w", err)
	}
	return out, nil
}

// WorkerRunning reports whether a worker leads River now, which only a
// running worker does.
func WorkerRunning(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	if err := tx.QueryRow(ctx, "SELECT platform_worker_running()").Scan(&ok); err != nil {
		return false, fmt.Errorf("jobs: asking about the worker: %w", err)
	}
	return ok, nil
}
