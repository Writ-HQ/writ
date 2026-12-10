package tenants

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// ListInvitations lists the pending invitations of the request's tenant.
func (h *Handler) ListInvitations(ctx context.Context, req oapi.ListInvitationsRequestObject) (oapi.ListInvitationsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(MemberManage) {
		return oapi.ListInvitations403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListInvitations400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
	}

	page, next, err := h.service.ListInvitations(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListInvitations400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidCursor(ctx))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListInvitations403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case err != nil:
		return nil, err
	}

	out := oapi.InvitationList{Data: make([]oapi.Invitation, len(page))}
	for i, inv := range page {
		out.Data[i] = toAPIInvitation(inv)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListInvitations200JSONResponse(out), nil
}

// CreateInvitation invites someone to the team of the request's tenant.
func (h *Handler) CreateInvitation(ctx context.Context, req oapi.CreateInvitationRequestObject) (oapi.CreateInvitationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	// Permission before validation.
	if !m.Role.Can(MemberManage) {
		return oapi.CreateInvitation403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	var email string
	var role Role
	sendEmail := true
	if req.Body != nil {
		email, role = req.Body.Email, Role(req.Body.Role)
		if req.Body.SendEmail != nil {
			sendEmail = *req.Body.SendEmail
		}
	}

	inv, token, err := h.service.Invite(ctx, user, m, email, role, sendEmail)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.CreateInvitation422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateInvitation403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CreateInvitation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case errors.Is(err, ErrAlreadyMember):
		return oapi.CreateInvitation409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(alreadyMember(ctx))}, nil
	case errors.Is(err, ErrTooManyInvitations):
		return oapi.CreateInvitation409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(
			apierror.New(ctx, apierror.TooManyInvitations, "The tenant has as many pending invitations as it may."))}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CreateInvitation201JSONResponse{Invitation: toAPIInvitation(inv)}
	if token != "" {
		out.Token = &token
	}
	return out, nil
}

// RevokeInvitation revokes a pending invitation of the request's tenant.
func (h *Handler) RevokeInvitation(ctx context.Context, req oapi.RevokeInvitationRequestObject) (oapi.RevokeInvitationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(MemberManage) {
		return oapi.RevokeInvitation403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}

	err = h.service.RevokeInvitation(ctx, user, m, uuid.UUID(req.InvitationId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RevokeInvitation403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RevokeInvitation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RevokeInvitation204Response{}, nil
}

// PreviewInvitation shows the invited person what an invitation offers.
func (h *Handler) PreviewInvitation(ctx context.Context, req oapi.PreviewInvitationRequestObject) (oapi.PreviewInvitationResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	token := ""
	if req.Body != nil {
		token = req.Body.Token
	}

	p, err := h.service.PreviewInvitation(ctx, user, token)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.PreviewInvitation422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.PreviewInvitation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.PreviewInvitation200JSONResponse{
		TenantName: p.TenantName, TenantKind: oapi.TenantKind(p.TenantKind),
		Role: oapi.Role(p.Role), ExpiresAt: p.ExpiresAt.UTC(),
	}, nil
}

// AcceptInvitation joins the caller to the team the invitation is for.
func (h *Handler) AcceptInvitation(ctx context.Context, req oapi.AcceptInvitationRequestObject) (oapi.AcceptInvitationResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	token := ""
	if req.Body != nil {
		token = req.Body.Token
	}

	m, err := h.service.AcceptInvitation(ctx, user, token)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.AcceptInvitation422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.AcceptInvitation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case errors.Is(err, ErrAlreadyMember):
		return oapi.AcceptInvitation409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(alreadyMember(ctx))}, nil
	case errors.Is(err, ErrReadOnly):
		return oapi.AcceptInvitation403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(
			apierror.New(ctx, apierror.WorkspaceReadOnly, "The workspace's trial has ended: it takes no one new."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.AcceptInvitation200JSONResponse(toAPI(m)), nil
}

func alreadyMember(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.AlreadyMember, "The person is already on the team.")
}

func toAPIInvitation(inv Invitation) oapi.Invitation {
	out := oapi.Invitation{
		Id:        openapi_types.UUID(inv.ID),
		Email:     inv.Email,
		Role:      oapi.Role(inv.Role),
		InvitedBy: openapi_types.UUID(inv.InvitedBy),
		Delivery:  oapi.InvitationDelivery(inv.Delivery),
		// In UTC, as the contract says; see toAPI.
		ExpiresAt: inv.ExpiresAt.UTC(),
		CreatedAt: inv.CreatedAt.UTC(),
	}
	if inv.EmailedAt != nil {
		at := inv.EmailedAt.UTC()
		out.EmailedAt = &at
	}
	if inv.EmailRejectedAt != nil {
		at := inv.EmailRejectedAt.UTC()
		out.EmailRejectedAt = &at
	}
	return out
}
