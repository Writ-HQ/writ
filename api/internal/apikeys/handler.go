package apikeys

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the API key operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("apikeys: handler reached without an authenticated user")
	errNoMembership = errors.New("apikeys: handler reached without a resolved tenant")
)

func userAndMembership(ctx context.Context) (auth.User, tenants.Membership, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoMembership
	}
	return user, m, nil
}

// ListAPIKeys lists the tenant's keys.
func (h *Handler) ListAPIKeys(ctx context.Context, req oapi.ListAPIKeysRequestObject) (oapi.ListAPIKeysResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit := "", 0
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListAPIKeys400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest,
				"The request is malformed.", apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")))}, nil
		}
	}
	keys, next, err := h.service.List(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListAPIKeys400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor,
			"The cursor is not valid for this request."))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListAPIKeys403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ApiKeyPage{Data: make([]oapi.ApiKey, len(keys))}
	for i, k := range keys {
		out.Data[i] = ToAPI(k)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListAPIKeys200JSONResponse(out), nil
}

// CreateAPIKey makes a key that acts as the caller.
func (h *Handler) CreateAPIKey(ctx context.Context, req oapi.CreateAPIKeyRequestObject) (oapi.CreateAPIKeyResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in New
	if b := req.Body; b != nil {
		in = New{Name: b.Name, Role: tenants.Role(b.Role), ExpiresAt: b.ExpiresAt}
	}
	created, err := h.service.Create(ctx, user, m, in)
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		code := apierror.DetailInvalid
		if inv.Required {
			code = apierror.DetailRequired
		}
		return oapi.CreateAPIKey422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(apierror.New(ctx,
			apierror.ValidationFailed, "The request body is invalid.", apierror.Detail(inv.Field, code, inv.Message)))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateAPIKey403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrTooMany):
		return oapi.CreateAPIKey409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.TooManyAPIKeys,
			"The workspace has as many API keys as it may. Revoke one first."))}, nil
	case err != nil:
		return nil, err
	}
	k := ToAPI(created.Key)
	return oapi.CreateAPIKey201JSONResponse{
		Id: k.Id, Name: k.Name, Role: k.Role, Prefix: k.Prefix, CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt,
		ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt, RevokedBy: k.RevokedBy,
		RequestsLast30Days: k.RequestsLast30Days, Status: oapi.CreatedApiKeyStatus(k.Status), Token: created.Token,
	}, nil
}

// RevokeAPIKey revokes a key.
func (h *Handler) RevokeAPIKey(ctx context.Context, req oapi.RevokeAPIKeyRequestObject) (oapi.RevokeAPIKeyResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.Revoke(ctx, user, m, uuid.UUID(req.ApiKeyId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RevokeAPIKey403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RevokeAPIKey404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound,
			"The resource was not found."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RevokeAPIKey204Response{}, nil
}

// ToAPI is a key as the API returns it.
func ToAPI(k Key) oapi.ApiKey {
	out := oapi.ApiKey{
		Id: openapi_types.UUID(k.ID), Name: k.Name, Role: oapi.ApiKeyRole(k.Role), Prefix: k.Prefix,
		CreatedBy: teammate(k.CreatedBy), CreatedAt: k.CreatedAt.UTC(), ExpiresAt: utc(k.ExpiresAt), LastUsedAt: utc(k.LastUsedAt),
		RevokedAt: utc(k.RevokedAt), RevokedBy: teammate(k.RevokedBy), RequestsLast30Days: k.Requests, Status: oapi.ApiKeyStatus(k.Status),
	}
	return out
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func utc[T interface{ UTC() T }](t *T) *T {
	if t == nil {
		return nil
	}
	u := (*t).UTC()
	return &u
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action."))
}
