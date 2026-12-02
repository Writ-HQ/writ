package contacts

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListCustomFields lists the tenant's custom fields.
func (h *Handler) ListCustomFields(ctx context.Context, req oapi.ListCustomFieldsRequestObject) (oapi.ListCustomFieldsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListCustomFields403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCustomFields400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListFields(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCustomFields400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCustomFields403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CustomFieldList{Data: make([]oapi.CustomField, len(page))}
	for i, f := range page {
		out.Data[i] = toAPIField(f)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCustomFields200JSONResponse(out), nil
}

// CreateCustomField adds a custom field.
func (h *Handler) CreateCustomField(ctx context.Context, req oapi.CreateCustomFieldRequestObject) (oapi.CreateCustomFieldResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.FieldManage) {
		return oapi.CreateCustomField403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var in FieldInput
	if req.Body != nil {
		in = FieldInput{Label: req.Body.Label, Kind: FieldKind(req.Body.Kind), Options: value(req.Body.Options)}
	}
	field, err := h.service.CreateField(ctx, user, m, in)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateCustomField422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateCustomField403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrFieldLabelTaken):
		return oapi.CreateCustomField409JSONResponse{ConflictJSONResponse: conflict(ctx, "The tenant already has a field with that label.")}, nil
	case errors.Is(err, ErrTooManyFields):
		return oapi.CreateCustomField409JSONResponse{ConflictJSONResponse: conflict(ctx, "The tenant has as many fields as it may.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateCustomField201JSONResponse(toAPIField(field)), nil
}

// UpdateCustomField renames a custom field or changes its options.
func (h *Handler) UpdateCustomField(ctx context.Context, req oapi.UpdateCustomFieldRequestObject) (oapi.UpdateCustomFieldResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.FieldManage) {
		return oapi.UpdateCustomField403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var c FieldChange
	if req.Body != nil {
		c = FieldChange{Label: req.Body.Label, Options: req.Body.Options}
	}
	field, err := h.service.UpdateField(ctx, user, m, uuid.UUID(req.FieldId), c)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateCustomField422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateCustomField403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateCustomField404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrFieldLabelTaken):
		return oapi.UpdateCustomField409JSONResponse{ConflictJSONResponse: conflict(ctx, "The tenant already has a field with that label.")}, nil
	case errors.Is(err, ErrOptionInUse):
		return oapi.UpdateCustomField409JSONResponse{ConflictJSONResponse: conflict(ctx, "An option being removed is some person's value.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateCustomField200JSONResponse(toAPIField(field)), nil
}

// DeleteCustomField deletes a custom field.
func (h *Handler) DeleteCustomField(ctx context.Context, req oapi.DeleteCustomFieldRequestObject) (oapi.DeleteCustomFieldResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteField(ctx, user, m, uuid.UUID(req.FieldId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteCustomField403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteCustomField404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteCustomField204Response{}, nil
}

// fromAPIFieldValues turns request values into FieldValues. A key that is
// not a field id is invalid.
func fromAPIFieldValues(in *oapi.FieldValuesInput) (FieldValues, error) {
	if in == nil {
		return nil, nil
	}
	out := make(FieldValues, len(*in))
	for key, v := range *in {
		id, err := uuid.Parse(key)
		if err != nil {
			return nil, invalid("fields", "Every key of fields must be a field id.")
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, invalid("fields."+key, "fields.%s is not a value.", key)
		}
		out[id] = raw
	}
	return out, nil
}

func toAPIFieldValues(values map[uuid.UUID]any) oapi.FieldValues {
	out := make(oapi.FieldValues, len(values))
	for id, v := range values {
		out[id.String()] = v
	}
	return out
}

func toAPIField(f Field) oapi.CustomField {
	return oapi.CustomField{
		Id: openapi_types.UUID(f.ID), Label: f.Label, Kind: oapi.CustomFieldKind(f.Kind), Options: orEmpty(f.Options),
		CreatedAt: f.CreatedAt.UTC(), UpdatedAt: f.UpdatedAt.UTC(),
	}
}
