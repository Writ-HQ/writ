package activities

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

// Handler implements the activity operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("activities: handler reached without an authenticated user")
	errNoMembership = errors.New("activities: handler reached without a resolved tenant")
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

// CreateActivity logs an activity on a person.
func (h *Handler) CreateActivity(ctx context.Context, req oapi.CreateActivityRequestObject) (oapi.CreateActivityResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	in := Input{}
	if req.Body != nil {
		k := Kind(req.Body.Kind)
		in = Input{Kind: &k, Summary: &req.Body.Summary, Details: req.Body.Details, OccurredAt: req.Body.OccurredAt}
	}
	a, err := h.service.Create(ctx, user, m, uuid.UUID(req.PersonId), in)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.CreateActivity422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalid)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateActivity403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CreateActivity404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateActivity201JSONResponse(ToAPI(a)), nil
}

// UpdateActivity changes an activity.
func (h *Handler) UpdateActivity(ctx context.Context, req oapi.UpdateActivityRequestObject) (oapi.UpdateActivityResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in Input
	if b := req.Body; b != nil {
		if b.Kind != nil {
			k := Kind(*b.Kind)
			in.Kind = &k
		}
		in.Summary, in.Details, in.OccurredAt = b.Summary, b.Details, b.OccurredAt
	}
	a, err := h.service.Update(ctx, user, m, uuid.UUID(req.ActivityId), in)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.UpdateActivity422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalid)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateActivity403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateActivity404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateActivity200JSONResponse(ToAPI(a)), nil
}

// DeleteActivity deletes an activity.
func (h *Handler) DeleteActivity(ctx context.Context, req oapi.DeleteActivityRequestObject) (oapi.DeleteActivityResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.Delete(ctx, user, m, uuid.UUID(req.ActivityId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteActivity403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteActivity404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteActivity204Response{}, nil
}

// ToAPI is an activity as the API returns it; the timeline uses it too.
func ToAPI(a Activity) oapi.Activity {
	out := oapi.Activity{
		Id: openapi_types.UUID(a.ID), PersonId: openapi_types.UUID(a.PersonID), Kind: oapi.ActivityKind(a.Kind),
		Summary: a.Summary, Details: a.Details, OccurredAt: a.OccurredAt.UTC(), Editable: a.Editable,
		CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
	}
	if a.RecordedBy != nil {
		out.RecordedBy = &oapi.Teammate{Id: openapi_types.UUID(a.RecordedBy.ID), DisplayName: a.RecordedBy.DisplayName}
	}
	return out
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}
