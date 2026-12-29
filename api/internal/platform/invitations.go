package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Invitations to Writ itself (decision 0105).

// ListAdminInvitations returns one page of invitations, newest first,
// naming the workspace each made.
func (h *Handler) ListAdminInvitations(ctx context.Context, req oapi.ListAdminInvitationsRequestObject) (oapi.ListAdminInvitationsResponseObject, error) {
	limit := DefaultPageSize
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListAdminInvitations400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
					apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")))}, nil
		}
	}
	after := uuid.Nil
	if c := req.Params.Cursor; c != nil && *c != "" {
		id, err := decodeCursor(*c)
		if err != nil {
			return oapi.ListAdminInvitations400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
		}
		after = id
	}
	out := oapi.AdminInvitationPage{Data: []oapi.AdminInvitation{}}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		rows, err := tenants.PlatformInvitations(ctx, tx, after, limit+1)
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
			if r.TenantID != uuid.Nil {
				ids = append(ids, r.TenantID)
			}
		}
		names, err := tenants.PlatformNames(ctx, tx, unique(ids))
		if err != nil {
			return err
		}
		out.Data = make([]oapi.AdminInvitation, len(rows))
		for i, r := range rows {
			out.Data[i] = toAPIInvitation(r, h.now())
			if w, ok := names[r.TenantID]; ok {
				out.Data[i].Workspace = &oapi.AdminWorkspaceName{Id: w.ID, Name: w.Name, Kind: oapi.TenantKind(w.Kind)}
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.ListAdminInvitations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: listing invitations: %w", err)
	}
	return oapi.ListAdminInvitations200JSONResponse(out), nil
}

// CreateAdminInvitation invites an address to Writ and queues the email.
func (h *Handler) CreateAdminInvitation(ctx context.Context, req oapi.CreateAdminInvitationRequestObject) (oapi.CreateAdminInvitationResponseObject, error) {
	if user, ok := auth.UserFromContext(ctx); ok && !user.PlatformAdmin {
		return oapi.CreateAdminInvitation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	if req.Body == nil {
		return oapi.CreateAdminInvitation400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "A request body is required."))}, nil
	}
	if h.inserter == nil {
		return oapi.CreateAdminInvitation503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(
			apierror.New(ctx, apierror.ProviderNotConfigured, "This server does not send email."))}, nil
	}
	var made tenants.WorkspaceInvitation
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		var err error
		made, err = tenants.InviteToWrit(ctx, tx, h.inserter, req.Body.Email, string(req.Body.Language))
		return err
	})
	var invalid *tenants.InvalidError
	switch {
	case errors.As(err, &invalid):
		code := apierror.DetailInvalid
		if invalid.Required {
			code = apierror.DetailRequired
		}
		return oapi.CreateAdminInvitation422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request is not valid.", apierror.Detail(invalid.Field, code, invalid.Message)))}, nil
	case errors.Is(err, errForbidden):
		return oapi.CreateAdminInvitation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: inviting: %w", err)
	}
	return oapi.CreateAdminInvitation201JSONResponse(toAPIInvitation(made, h.now())), nil
}

// RevokeAdminInvitation takes back an open invitation.
func (h *Handler) RevokeAdminInvitation(ctx context.Context, req oapi.RevokeAdminInvitationRequestObject) (oapi.RevokeAdminInvitationResponseObject, error) {
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		return tenants.RevokeInvitationToWrit(ctx, tx, req.AdminInvitationId)
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.RevokeAdminInvitation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, tenants.ErrNotFound):
		return oapi.RevokeAdminInvitation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: revoking an invitation: %w", err)
	}
	return oapi.RevokeAdminInvitation204Response{}, nil
}

func toAPIInvitation(i tenants.WorkspaceInvitation, now time.Time) oapi.AdminInvitation {
	out := oapi.AdminInvitation{
		Id: i.ID, Email: i.Email, Language: oapi.AdminInvitationLanguage(i.Language),
		Status: oapi.AdminInvitationStatusOpen, EmailStatus: oapi.AdminInvitationEmailStatusSending,
		ExpiresAt: i.ExpiresAt.UTC(), CreatedAt: i.CreatedAt.UTC(),
	}
	switch {
	case i.UsedAt != nil:
		out.Status = oapi.AdminInvitationStatusUsed
	case i.RevokedAt != nil:
		out.Status = oapi.AdminInvitationStatusRevoked
	case !i.ExpiresAt.After(now):
		out.Status = oapi.AdminInvitationStatusExpired
	}
	switch {
	case i.EmailRejectedAt != nil:
		out.EmailStatus = oapi.AdminInvitationEmailStatusRejected
	case i.EmailedAt != nil:
		out.EmailStatus = oapi.AdminInvitationEmailStatusSent
	}
	return out
}
