package platform

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Error tracking (decision 0079): errors grouped by fingerprint, for
// platform administrators. Types, safe summaries, routes and stacks:
// never an error's own text.

// errorEventsShown is how many of an error's latest occurrences its page
// shows.
const errorEventsShown = 50

// ListAdminErrors returns one page of errors, last seen first.
func (h *Handler) ListAdminErrors(ctx context.Context, req oapi.ListAdminErrorsRequestObject) (oapi.ListAdminErrorsResponseObject, error) {
	p := req.Params
	bad := func(code apierror.Code, message string, d ...oapi.ErrorDetail) oapi.ListAdminErrorsResponseObject {
		return oapi.ListAdminErrors400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx, code, message, d...))}
	}
	limit := DefaultPageSize
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return bad(apierror.BadRequest, "The request is malformed.", apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")), nil
		}
	}
	var f errtrack.Filter
	if p.Status != nil {
		switch *p.Status {
		case oapi.AdminErrorStatusOpen, oapi.AdminErrorStatusResolved, oapi.AdminErrorStatusIgnored:
			f.Status = string(*p.Status)
		default:
			return bad(apierror.BadRequest, "The request is malformed.", apierror.Detail("status", apierror.DetailInvalid, "The parameter is missing or invalid.")), nil
		}
	}
	if p.Service != nil {
		switch *p.Service {
		case oapi.AdminErrorServiceApi, oapi.AdminErrorServiceWorker, oapi.AdminErrorServiceWeb:
			f.Service = string(*p.Service)
		default:
			return bad(apierror.BadRequest, "The request is malformed.", apierror.Detail("service", apierror.DetailInvalid, "The parameter is missing or invalid.")), nil
		}
	}
	var after *errtrack.Cursor
	if p.Cursor != nil && *p.Cursor != "" {
		c, err := decodeErrorCursor(*p.Cursor)
		if err != nil {
			return bad(apierror.InvalidCursor, "The cursor is not valid for this request."), nil
		}
		after = &c
	}
	now := h.now()
	out := oapi.AdminErrorPage{Data: []oapi.AdminError{}}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		groups, err := errtrack.Groups(ctx, tx, now, f, after, limit+1)
		if err != nil {
			return err
		}
		if len(groups) > limit {
			groups = groups[:limit]
			last := groups[limit-1]
			next := encodeErrorCursor(errtrack.Cursor{LastSeen: last.LastSeen, ID: last.ID})
			out.Page.NextCursor = &next
		}
		for _, g := range groups {
			out.Data = append(out.Data, errorGroup(g))
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.ListAdminErrors403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: listing errors: %w", err)
	}
	return oapi.ListAdminErrors200JSONResponse(out), nil
}

func errorGroup(g errtrack.Group) oapi.AdminError {
	return oapi.AdminError{
		Id: g.ID, Service: oapi.AdminErrorService(g.Service), Level: oapi.AdminErrorLevel(g.Level), Type: g.Type, Summary: g.Summary,
		Route: g.Route, JobKind: g.JobKind, Status: oapi.AdminErrorStatus(g.Status), Occurrences: g.Occurrences,
		LastDay: g.LastDay, LastWeek: g.LastWeek, FirstSeenAt: g.FirstSeen.UTC(), LastSeenAt: g.LastSeen.UTC(),
	}
}

// GetAdminError returns one error and its latest occurrences, naming the
// workspace and account each happened to.
func (h *Handler) GetAdminError(ctx context.Context, req oapi.GetAdminErrorRequestObject) (oapi.GetAdminErrorResponseObject, error) {
	now := h.now()
	var out oapi.AdminErrorDetail
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		g, err := errtrack.GroupByID(ctx, tx, now, req.ErrorId)
		if err != nil {
			return err
		}
		out.Error = errorGroup(g)
		events, err := errtrack.Events(ctx, tx, g.ID, errorEventsShown)
		if err != nil {
			return err
		}
		var userIDs, tenantIDs []uuid.UUID
		for _, e := range events {
			if e.UserID != uuid.Nil {
				userIDs = append(userIDs, e.UserID)
			}
			if e.TenantID != uuid.Nil {
				tenantIDs = append(tenantIDs, e.TenantID)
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
		out.Events = make([]oapi.AdminErrorEvent, len(events))
		for i, e := range events {
			ev := oapi.AdminErrorEvent{
				Id: e.ID, OccurredAt: e.OccurredAt.UTC(), Release: e.Release, Environment: e.Environment,
				RequestId: e.RequestID, Frames: errorFrames(e.Frames),
			}
			if e.Status != 0 {
				status := e.Status
				ev.StatusCode = &status
			}
			if w, ok := workspaces[e.TenantID]; ok {
				ev.Workspace = &oapi.AdminJobWorkspace{Id: w.ID, Name: w.Name}
			}
			if e.UserID != uuid.Nil {
				who := person(e.UserID, people)
				ev.Account = &who
			}
			out.Events[i] = ev
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.GetAdminError403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, errtrack.ErrNoSuchGroup):
		return oapi.GetAdminError404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: reading an error: %w", err)
	}
	return oapi.GetAdminError200JSONResponse(out), nil
}

func errorFrames(frames []errreport.Frame) []oapi.ErrorFrame {
	out := make([]oapi.ErrorFrame, len(frames))
	for i, f := range frames {
		out[i] = oapi.ErrorFrame{Function: f.Function, File: f.File, Line: f.Line}
		if f.InApp {
			inApp := true
			out[i].InApp = &inApp
		}
	}
	return out
}

// ResolveAdminError marks an error resolved; it opens again if it
// happens again.
func (h *Handler) ResolveAdminError(ctx context.Context, req oapi.ResolveAdminErrorRequestObject) (oapi.ResolveAdminErrorResponseObject, error) {
	o := h.setErrorStatus(ctx, req.ErrorId, errtrack.StatusResolved, adminlog.ErrorResolved)
	switch {
	case o.forbidden != nil:
		return oapi.ResolveAdminError403JSONResponse{ForbiddenJSONResponse: *o.forbidden}, nil
	case o.notFound != nil:
		return oapi.ResolveAdminError404JSONResponse{NotFoundJSONResponse: *o.notFound}, nil
	case o.err != nil:
		return nil, o.err
	}
	return oapi.ResolveAdminError204Response{}, nil
}

// IgnoreAdminError ignores an error: it is still counted.
func (h *Handler) IgnoreAdminError(ctx context.Context, req oapi.IgnoreAdminErrorRequestObject) (oapi.IgnoreAdminErrorResponseObject, error) {
	o := h.setErrorStatus(ctx, req.ErrorId, errtrack.StatusIgnored, adminlog.ErrorIgnored)
	switch {
	case o.forbidden != nil:
		return oapi.IgnoreAdminError403JSONResponse{ForbiddenJSONResponse: *o.forbidden}, nil
	case o.notFound != nil:
		return oapi.IgnoreAdminError404JSONResponse{NotFoundJSONResponse: *o.notFound}, nil
	case o.err != nil:
		return nil, o.err
	}
	return oapi.IgnoreAdminError204Response{}, nil
}

// ReopenAdminError opens a resolved or ignored error again.
func (h *Handler) ReopenAdminError(ctx context.Context, req oapi.ReopenAdminErrorRequestObject) (oapi.ReopenAdminErrorResponseObject, error) {
	o := h.setErrorStatus(ctx, req.ErrorId, errtrack.StatusOpen, adminlog.ErrorReopened)
	switch {
	case o.forbidden != nil:
		return oapi.ReopenAdminError403JSONResponse{ForbiddenJSONResponse: *o.forbidden}, nil
	case o.notFound != nil:
		return oapi.ReopenAdminError404JSONResponse{NotFoundJSONResponse: *o.notFound}, nil
	case o.err != nil:
		return nil, o.err
	}
	return oapi.ReopenAdminError204Response{}, nil
}

// setErrorStatus changes a group's status and records it, unless it
// already had it: asking twice records once.
func (h *Handler) setErrorStatus(ctx context.Context, id uuid.UUID, status string, action adminlog.Action) outcome {
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		c, err := errtrack.SetStatus(ctx, tx, id, status)
		if err != nil || c.Was == status {
			return err
		}
		// The type is safe to keep: errreport captures it for that.
		return adminlog.Record(ctx, tx, adminlog.Event{
			Action: action, Target: adminlog.TargetError, TargetID: id,
			Metadata: map[string]any{"from": c.Was, "type": c.Type},
		})
	})
	switch {
	case errors.Is(err, errForbidden):
		return forbiddenOutcome(ctx)
	case errors.Is(err, errtrack.ErrNoSuchGroup):
		return notFoundOutcome(ctx)
	case err != nil:
		return outcome{err: fmt.Errorf("platform: changing an error's status: %w", err)}
	}
	return outcome{}
}

// An error cursor is the last group's last-seen time and id.
func encodeErrorCursor(c errtrack.Cursor) string {
	raw := binary.BigEndian.AppendUint64(nil, uint64(c.LastSeen.UnixMicro())) //nolint:gosec // times after 1970
	raw = append(raw, c.ID[:]...)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeErrorCursor(cursor string) (errtrack.Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != 24 {
		return errtrack.Cursor{}, errors.New("platform: not a cursor")
	}
	id, err := uuid.FromBytes(raw[8:])
	if err != nil || id == uuid.Nil {
		return errtrack.Cursor{}, errors.New("platform: not a cursor")
	}
	micros := int64(binary.BigEndian.Uint64(raw[:8])) //nolint:gosec // checked below
	if micros <= 0 {
		return errtrack.Cursor{}, errors.New("platform: not a cursor")
	}
	return errtrack.Cursor{LastSeen: time.UnixMicro(micros).UTC(), ID: id}, nil
}
