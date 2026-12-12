// Package platform serves the admin panel (decision 0076): counts across
// Writ and the record of what platform administrators did. It owns no
// tables. It reads through the modules that own them, each in one
// database.WithUser transaction as the caller, and every one of those
// reads checks again, in the database, that the caller is a platform
// administrator whose account is not locked. Nothing here shows what is
// inside a workspace.
package platform

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Page sizes, as everywhere in the API.
const (
	DefaultPageSize = 25
	MaxPageSize     = 100
)

// week is what the overview means by "this week": the last seven days.
const week = 7 * 24 * time.Hour

var errNoUser = errors.New("platform: handler reached without an authenticated user")

// errForbidden is the database refusing a caller who is not a platform
// administrator, or whose account was locked since the request began.
var errForbidden = errors.New("platform: not a platform administrator")

// Handler implements the admin panel's operations of
// oapi.StrictServerInterface.
type Handler struct {
	db        database.Beginner
	confirmer Confirmer
	inserter  jobs.Inserter
	team      Team
	provider  Provider
	system    System
	now       func() time.Time
}

// NewHandler returns a Handler. db is the application pool. confirmer is
// nil when this server does not run Writ's own sign-in: suspending is then
// 503. inserter is nil when the server sends no email: owners are then not
// told of a suspension.
func NewHandler(db database.Beginner, confirmer Confirmer, inserter jobs.Inserter) *Handler {
	return &Handler{db: db, confirmer: confirmer, inserter: inserter, now: time.Now}
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied, "Only Writ's platform administrators can use the admin panel."))
}

// asAdmin runs fn as the caller, who must be a platform administrator.
func (h *Handler) asAdmin(ctx context.Context, fn func(user auth.User, tx pgx.Tx) error) error {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return errNoUser
	}
	if !user.PlatformAdmin {
		return errForbidden
	}
	err := database.WithUser(ctx, h.db, user.ID, func(tx pgx.Tx) error { return fn(user, tx) })
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42501" {
		return errForbidden
	}
	return err
}

// GetAdminOverview counts workspaces, accounts, mailings waiting for
// review and jobs that failed in the last day.
func (h *Handler) GetAdminOverview(ctx context.Context, _ oapi.GetAdminOverviewRequestObject) (oapi.GetAdminOverviewResponseObject, error) {
	now := h.now()
	var out oapi.AdminOverview
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		counts, err := tenants.PlatformCounts(ctx, tx, now.Add(-week), now.Add(week))
		if err != nil {
			return err
		}
		out.Workspaces = summarise(counts)
		accounts, err := auth.PlatformCounts(ctx, tx, now.Add(-week))
		if err != nil {
			return err
		}
		out.Accounts = oapi.AdminAccountCounts{
			Total: accounts.Accounts, Locked: accounts.Locked, PlatformAdmins: accounts.Admins, CreatedThisWeek: accounts.CreatedSince,
		}
		if out.MailingsInReview, err = messaging.ReviewsWaiting(ctx, tx); err != nil {
			return err
		}
		if out.FailedJobs, err = jobs.FailedSince(ctx, tx, now.Add(-24*time.Hour)); err != nil {
			return err
		}
		errorCounts, err := errtrack.CountGroups(ctx, tx, now.Add(-24*time.Hour))
		out.Errors = oapi.AdminErrorCounts{NewToday: errorCounts.NewSince, Open: errorCounts.Open}
		return err
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.GetAdminOverview403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: the overview: %w", err)
	}
	return oapi.GetAdminOverview200JSONResponse(out), nil
}

// summarise adds the rows up by kind and by billing status, each in a
// fixed order so the panel does not reshuffle.
func summarise(rows []tenants.WorkspaceCount) oapi.AdminWorkspaceCounts {
	w := oapi.AdminWorkspaceCounts{ByKind: []oapi.AdminKindCount{}, ByBillingStatus: []oapi.AdminBillingCount{}}
	byKind := map[string]int64{}
	byStatus := map[string]int64{}
	for _, r := range rows {
		w.Total += r.Workspaces
		w.CreatedThisWeek += r.CreatedSince
		w.TrialsEndingThisWeek += r.TrialsEnding
		byKind[string(r.Kind)] += r.Workspaces
		byStatus[r.BillingStatus] += r.Workspaces
	}
	for _, k := range slices.Sorted(maps.Keys(byKind)) {
		w.ByKind = append(w.ByKind, oapi.AdminKindCount{Kind: oapi.TenantKind(k), Count: byKind[k]})
	}
	for _, st := range slices.Sorted(maps.Keys(byStatus)) {
		w.ByBillingStatus = append(w.ByBillingStatus, oapi.AdminBillingCount{Status: oapi.BillingStatus(st), Count: byStatus[st]})
	}
	return w
}

// ListAdminActivity returns one page of what platform administrators did,
// newest first, naming who did it, the account it was done to and the
// workspace it concerns.
func (h *Handler) ListAdminActivity(ctx context.Context, req oapi.ListAdminActivityRequestObject) (oapi.ListAdminActivityResponseObject, error) {
	p := req.Params
	limit := DefaultPageSize
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListAdminActivity400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
					apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")))}, nil
		}
	}
	after := uuid.Nil
	if p.Cursor != nil && *p.Cursor != "" {
		id, err := decodeCursor(*p.Cursor)
		if err != nil {
			return oapi.ListAdminActivity400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
		}
		after = id
	}

	out := oapi.AdminActivityPage{Data: []oapi.AdminActivity{}}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		rows, err := adminlog.List(ctx, tx, after, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next := encodeCursor(rows[limit-1].ID)
			out.Page.NextCursor = &next
		}
		var userIDs, tenantIDs []uuid.UUID
		for _, r := range rows {
			userIDs = append(userIDs, r.ActorID)
			if r.Target == adminlog.TargetUser {
				userIDs = append(userIDs, r.TargetID)
			}
			if r.TenantID != uuid.Nil {
				tenantIDs = append(tenantIDs, r.TenantID)
			}
		}
		people, err := auth.PlatformPeople(ctx, tx, unique(userIDs))
		if err != nil {
			return err
		}
		workspaces, err := tenants.PlatformNames(ctx, tx, unique(tenantIDs))
		if err != nil {
			return err
		}
		out.Data = make([]oapi.AdminActivity, len(rows))
		for i, r := range rows {
			a := oapi.AdminActivity{
				Id: r.ID, Action: r.Action, Actor: person(r.ActorID, people),
				TargetType: oapi.AdminActivityTargetType(r.Target),
				Metadata:   r.Metadata, CreatedAt: r.CreatedAt.UTC(),
			}
			if a.Metadata == nil {
				a.Metadata = map[string]any{}
			}
			if r.TargetID != uuid.Nil {
				target := r.TargetID
				a.TargetId = &target
			}
			if r.Reason != "" {
				reason := r.Reason
				a.Reason = &reason
			}
			if r.Target == adminlog.TargetUser {
				target := person(r.TargetID, people)
				a.TargetUser = &target
			}
			if w, ok := workspaces[r.TenantID]; ok {
				a.Workspace = &oapi.AdminWorkspaceName{Id: w.ID, Name: w.Name, Kind: oapi.TenantKind(w.Kind)}
			}
			out.Data[i] = a
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.ListAdminActivity403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: listing activity: %w", err)
	}
	return oapi.ListAdminActivity200JSONResponse(out), nil
}

func person(id uuid.UUID, people map[uuid.UUID]auth.PlatformAccount) oapi.AdminPerson {
	p := people[id]
	return oapi.AdminPerson{Id: id, DisplayName: p.DisplayName, Email: p.Email}
}

func unique(ids []uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(ids)
}

// A cursor is the id of the last entry on the previous page.
func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, errors.New("platform: not a cursor")
	}
	return id, nil
}
