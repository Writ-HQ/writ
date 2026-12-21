package cases

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// ListAgencies lists the workspace's agencies (decision 0098).
func (h *Handler) ListAgencies(ctx context.Context, _ oapi.ListAgenciesRequestObject) (oapi.ListAgenciesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.service.ListAgencies(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListAgencies403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ListAgencies200JSONResponse{Data: make([]oapi.Agency, len(list))}
	for i, a := range list {
		out.Data[i] = toAPIAgency(a)
	}
	return out, nil
}

// CreateAgency adds an agency.
func (h *Handler) CreateAgency(ctx context.Context, req oapi.CreateAgencyRequestObject) (oapi.CreateAgencyResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.CreateAgency(ctx, user, m, agencyInput(req.Body))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateAgency422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateAgency403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrAgencyNameTaken):
		return oapi.CreateAgency409JSONResponse{ConflictJSONResponse: agencyNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateAgency201JSONResponse(toAPIAgency(a)), nil
}

// UpdateAgency changes an agency.
func (h *Handler) UpdateAgency(ctx context.Context, req oapi.UpdateAgencyRequestObject) (oapi.UpdateAgencyResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.UpdateAgency(ctx, user, m, uuid.UUID(req.AgencyId), agencyInput(req.Body))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateAgency422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateAgency403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateAgency404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAgencyNameTaken):
		return oapi.UpdateAgency409JSONResponse{ConflictJSONResponse: agencyNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateAgency200JSONResponse(toAPIAgency(a)), nil
}

// DeleteAgency takes an agency off the list.
func (h *Handler) DeleteAgency(ctx context.Context, req oapi.DeleteAgencyRequestObject) (oapi.DeleteAgencyResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteAgency(ctx, user, m, uuid.UUID(req.AgencyId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteAgency403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteAgency404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteAgency204Response{}, nil
}

func agencyInput(body *oapi.AgencyInput) AgencyInput {
	if body == nil {
		return AgencyInput{}
	}
	in := AgencyInput{Name: body.Name, Email: body.Email}
	if body.ResponseDays != nil {
		in.ResponseDays = *body.ResponseDays
		if in.ResponseDays == 0 {
			in.ResponseDays = -1 // 0 given is out of range, not the default
		}
	}
	return in
}

func toAPIAgency(a Agency) oapi.Agency {
	return oapi.Agency{Id: a.ID, Name: a.Name, Email: a.Email, ResponseDays: a.ResponseDays, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

func agencyNameTaken(ctx context.Context) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict, "The workspace already has an agency with that name."))
}
