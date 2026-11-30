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

// ListMembers lists the team of the request's tenant.
func (h *Handler) ListMembers(ctx context.Context, req oapi.ListMembersRequestObject) (oapi.ListMembersResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	// Permission before validation.
	if !m.Role.Can(MemberRead) {
		return oapi.ListMembers403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListMembers400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
	}

	page, next, err := h.service.ListMembers(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListMembers400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidCursor(ctx))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListMembers403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case err != nil:
		return nil, err
	}

	out := oapi.MemberList{Data: make([]oapi.Member, len(page))}
	for i, member := range page {
		out.Data[i] = toAPIMember(member)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListMembers200JSONResponse(out), nil
}

// UpdateMember changes a member's role.
func (h *Handler) UpdateMember(ctx context.Context, req oapi.UpdateMemberRequestObject) (oapi.UpdateMemberResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	// Permission before validation.
	if !m.Role.Can(MemberManage) {
		return oapi.UpdateMember403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	var role Role
	if req.Body != nil {
		role = Role(req.Body.Role)
	}

	member, err := h.service.ChangeRole(ctx, user, m, uuid.UUID(req.MemberId), role)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.UpdateMember422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateMember403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateMember404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case errors.Is(err, ErrLastOwner):
		return oapi.UpdateMember409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(lastOwner(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateMember200JSONResponse(toAPIMember(member)), nil
}

// RemoveMember removes a member, or lets the caller leave.
func (h *Handler) RemoveMember(ctx context.Context, req oapi.RemoveMemberRequestObject) (oapi.RemoveMemberResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}

	err = h.service.RemoveMember(ctx, user, m, uuid.UUID(req.MemberId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RemoveMember403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RemoveMember404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case errors.Is(err, ErrLastOwner):
		return oapi.RemoveMember409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(lastOwner(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RemoveMember204Response{}, nil
}

// userAndMembership returns the request's user and their membership of
// its tenant. Either missing is a wiring mistake and fails closed.
func userAndMembership(ctx context.Context) (auth.User, Membership, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return auth.User{}, Membership{}, errNoUser
	}
	m, ok := MembershipFromContext(ctx)
	if !ok {
		return auth.User{}, Membership{}, errNoMembership
	}
	return user, m, nil
}

func lastOwner(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.LastOwner, "The tenant must keep at least one owner.")
}

func toAPIMember(m Member) oapi.Member {
	return oapi.Member{
		Id:          openapi_types.UUID(m.ID),
		UserId:      openapi_types.UUID(m.UserID),
		DisplayName: m.DisplayName,
		Email:       m.Email,
		Role:        oapi.Role(m.Role),
		// In UTC, as the contract says; see toAPI.
		CreatedAt: m.CreatedAt.UTC(),
		UpdatedAt: m.UpdatedAt.UTC(),
	}
}
