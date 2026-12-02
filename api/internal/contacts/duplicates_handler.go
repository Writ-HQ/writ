package contacts

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListDuplicates suggests people who may be the same as this one.
func (h *Handler) ListDuplicates(ctx context.Context, req oapi.ListDuplicatesRequestObject) (oapi.ListDuplicatesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	dups, err := h.service.FindDuplicates(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListDuplicates403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListDuplicates404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.DuplicateList{Data: make([]oapi.Duplicate, len(dups))}
	for i, d := range dups {
		reasons := make([]oapi.DuplicateReason, len(d.Reasons))
		for j, r := range d.Reasons {
			reasons[j] = oapi.DuplicateReason(r)
		}
		out.Data[i] = oapi.Duplicate{Person: toAPIPerson(d.Person), Reasons: reasons}
	}
	return oapi.ListDuplicates200JSONResponse(out), nil
}

// MergePerson merges a duplicate into a person.
func (h *Handler) MergePerson(ctx context.Context, req oapi.MergePersonRequestObject) (oapi.MergePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) || !m.Role.Can(tenants.PersonDelete) {
		return oapi.MergePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var dup uuid.UUID
	if req.Body != nil {
		dup = uuid.UUID(req.Body.DuplicateId)
	}
	p, err := h.service.Merge(ctx, user, m, uuid.UUID(req.PersonId), dup)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.MergePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.MergePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.MergePerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.MergePerson200JSONResponse(toAPIPerson(p)), nil
}
