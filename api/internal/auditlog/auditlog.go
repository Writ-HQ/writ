// Package auditlog shows a workspace's owners its audit log (decision
// 0043). It owns no tables: it reads audit_log through the audit module
// and names the people in it through auth.People.
package auditlog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Page sizes, as everywhere in the API.
const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

var entityType = regexp.MustCompile(`^[a-z_]{1,40}$`)

var (
	errNoUser       = errors.New("auditlog: handler reached without an authenticated user")
	errNoMembership = errors.New("auditlog: handler reached without a resolved tenant")
)

// Handler implements ListAuditEvents of oapi.StrictServerInterface.
type Handler struct {
	db database.Beginner
}

// NewHandler returns a Handler.
func NewHandler(db database.Beginner) *Handler {
	return &Handler{db: db}
}

// ListAuditEvents returns one page of the workspace's audit log.
func (h *Handler) ListAuditEvents(ctx context.Context, req oapi.ListAuditEventsRequestObject) (oapi.ListAuditEventsResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return nil, errNoMembership
	}
	if !m.Role.Can(tenants.AuditRead) {
		return oapi.ListAuditEvents403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(
			apierror.New(ctx, apierror.PermissionDenied, "Only the workspace's owners can read its audit log."))}, nil
	}
	p := req.Params
	limit := DefaultPageSize
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return badParam(ctx, "limit"), nil
		}
	}
	after := uuid.Nil
	if p.Cursor != nil && *p.Cursor != "" {
		id, err := decodeCursor(*p.Cursor)
		if err != nil {
			return oapi.ListAuditEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
		}
		after = id
	}
	var f audit.Filter
	if p.ActorId != nil {
		f.ActorID = uuid.UUID(*p.ActorId)
	}
	if p.EntityType != nil {
		if !entityType.MatchString(*p.EntityType) {
			return badParam(ctx, "entity_type"), nil
		}
		f.EntityType = *p.EntityType
	}
	if p.EntityId != nil {
		f.EntityID = uuid.UUID(*p.EntityId)
	}

	out := oapi.AuditEventPage{Data: []oapi.AuditEvent{}}
	err := database.WithTenant(ctx, h.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := audit.List(ctx, tx, f, after, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next := encodeCursor(rows[limit-1].ID)
			out.Page.NextCursor = &next
		}
		var ids []uuid.UUID
		for _, r := range rows {
			if r.ActorUserID.Valid {
				ids = append(ids, r.ActorUserID.UUID)
			}
		}
		team, err := auth.People(ctx, tx, ids)
		if err != nil {
			return err
		}
		out.Data = make([]oapi.AuditEvent, len(rows))
		for i, r := range rows {
			e := oapi.AuditEvent{
				Id: r.ID, Action: r.Action, EntityType: r.EntityType, CreatedAt: r.CreatedAt.UTC(),
				Metadata: map[string]any{},
			}
			if r.EntityID.Valid {
				id := r.EntityID.UUID
				e.EntityId = &id
			}
			if r.ActorUserID.Valid {
				e.Actor = &oapi.Teammate{Id: r.ActorUserID.UUID, DisplayName: team[r.ActorUserID.UUID].DisplayName}
			}
			if len(r.Metadata) > 0 {
				if err := json.Unmarshal(r.Metadata, &e.Metadata); err != nil {
					return fmt.Errorf("auditlog: decoding an event's metadata: %w", err)
				}
			}
			out.Data[i] = e
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("auditlog: listing events: %w", err)
	}
	return oapi.ListAuditEvents200JSONResponse(out), nil
}

func badParam(ctx context.Context, name string) oapi.ListAuditEvents400JSONResponse {
	return oapi.ListAuditEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
		apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
			apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))}
}

// A cursor is the id of the last event on the previous page.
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
		return uuid.Nil, errors.New("auditlog: not a cursor")
	}
	return id, nil
}
