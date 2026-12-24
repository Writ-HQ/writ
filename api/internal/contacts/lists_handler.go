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

// ListLists lists the lists the caller may read.
func (h *Handler) ListLists(ctx context.Context, req oapi.ListListsRequestObject) (oapi.ListListsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ListRead) {
		return oapi.ListLists403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListLists400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListLists(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListLists400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListLists403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ListPage{Data: make([]oapi.List, len(page))}
	for i, l := range page {
		out.Data[i] = toAPIList(l)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListLists200JSONResponse(out), nil
}

// CreateList makes a list.
func (h *Handler) CreateList(ctx context.Context, req oapi.CreateListRequestObject) (oapi.CreateListResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ListManage) {
		return oapi.CreateList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var (
		name string
		f    ListFilter
	)
	if req.Body != nil {
		name = req.Body.Name
		if f, err = fromAPIListFilter(req.Body.Filter); err != nil {
			var invalidErr *InvalidError
			if errors.As(err, &invalidErr) {
				return oapi.CreateList422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
			}
			return nil, err
		}
	}
	l, err := h.service.CreateList(ctx, user, m, name, f)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateList422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrListNameTaken):
		return oapi.CreateList409JSONResponse{ConflictJSONResponse: conflict(ctx, "The tenant already has a list with that name.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateList201JSONResponse(toAPIList(l)), nil
}

// GetList returns one list.
func (h *Handler) GetList(ctx context.Context, req oapi.GetListRequestObject) (oapi.GetListResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	l, err := h.service.GetList(ctx, user, m, uuid.UUID(req.ListId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetList404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetList200JSONResponse(toAPIList(l)), nil
}

// UpdateList renames a list or changes its filter.
func (h *Handler) UpdateList(ctx context.Context, req oapi.UpdateListRequestObject) (oapi.UpdateListResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ListManage) {
		return oapi.UpdateList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var (
		name *string
		f    *ListFilter
	)
	if req.Body != nil {
		name = req.Body.Name
		if req.Body.Filter != nil {
			filter, err := fromAPIListFilter(req.Body.Filter)
			var invalidErr *InvalidError
			if errors.As(err, &invalidErr) {
				return oapi.UpdateList422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
			}
			if err != nil {
				return nil, err
			}
			f = &filter
		}
	}
	l, err := h.service.UpdateList(ctx, user, m, uuid.UUID(req.ListId), name, f)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateList422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateList404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrListNameTaken):
		return oapi.UpdateList409JSONResponse{ConflictJSONResponse: conflict(ctx, "The tenant already has a list with that name.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateList200JSONResponse(toAPIList(l)), nil
}

// DeleteList deletes a list.
func (h *Handler) DeleteList(ctx context.Context, req oapi.DeleteListRequestObject) (oapi.DeleteListResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteList(ctx, user, m, uuid.UUID(req.ListId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteList404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteList204Response{}, nil
}

// ListPeopleInList lists the people a list matches now.
func (h *Handler) ListPeopleInList(ctx context.Context, req oapi.ListPeopleInListRequestObject) (oapi.ListPeopleInListResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ListRead) {
		return oapi.ListPeopleInList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListPeopleInList400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.PeopleInList(ctx, user, m, uuid.UUID(req.ListId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListPeopleInList400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListPeopleInList403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListPeopleInList404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ListPeopleInList200JSONResponse(toAPIPersonList(page, next)), nil
}

// SetListAssignees chooses who a list is assigned to.
func (h *Handler) SetListAssignees(ctx context.Context, req oapi.SetListAssigneesRequestObject) (oapi.SetListAssigneesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ListManage) {
		return oapi.SetListAssignees403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var ids []uuid.UUID
	var version int32
	if req.Body != nil {
		ids = fromAPIIDs(&req.Body.UserIds)
		version = req.Body.Version
	}
	l, err := h.service.SetAssignees(ctx, user, m, uuid.UUID(req.ListId), ids, version)
	var invalidErr *InvalidError
	switch {
	case errors.Is(err, ErrConflict):
		return oapi.SetListAssignees409JSONResponse{ConflictJSONResponse: conflict(ctx,
			"The list's assignees have changed since this version. Read the list again.")}, nil
	case errors.As(err, &invalidErr):
		return oapi.SetListAssignees422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.SetListAssignees403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.SetListAssignees404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SetListAssignees200JSONResponse(toAPIList(l)), nil
}

// ListFilterFromAPI reads a list filter as the API sends it, for other
// modules that filter people as a list does (the map).
func ListFilterFromAPI(in *oapi.ListFilter) (ListFilter, error) { return fromAPIListFilter(in) }

// ListFilterToAPI is a filter as the API shows it.
func ListFilterToAPI(f ListFilter) oapi.ListFilter { return toAPIListFilter(f) }

func fromAPIListFilter(in *oapi.ListFilter) (ListFilter, error) {
	var f ListFilter
	if in == nil {
		return f, nil
	}
	f.TagIDs = fromAPIIDs(in.TagIds)
	if in.Language != nil {
		f.Language = string(*in.Language)
	}
	if in.Consent != nil {
		f.Consent = &ConsentCondition{Channel: Channel(in.Consent.Channel), Status: ConsentStatus(in.Consent.Status)}
	}
	f.City, f.PostalPrefix = value(in.City), value(in.PostalPrefix)
	if in.DistrictId != nil {
		id := uuid.UUID(*in.DistrictId)
		f.DistrictID = &id
	}
	f.HasEmail, f.HasPhone = in.HasEmail, in.HasPhone
	if in.Fields != nil {
		for i, c := range *in.Fields {
			raw, err := json.Marshal(c.Value)
			if err != nil {
				return ListFilter{}, invalid("filter.fields", "filter.fields[%d].value is not a value.", i)
			}
			f.Fields = append(f.Fields, FieldCondition{FieldID: uuid.UUID(c.FieldId), Value: raw})
		}
	}
	return f, nil
}

func toAPIListFilter(f ListFilter) oapi.ListFilter {
	var out oapi.ListFilter
	if len(f.TagIDs) > 0 {
		ids := make([]openapi_types.UUID, len(f.TagIDs))
		for i, id := range f.TagIDs {
			ids[i] = openapi_types.UUID(id)
		}
		out.TagIds = &ids
	}
	if f.Language != "" {
		l := oapi.PersonLanguage(f.Language)
		out.Language = &l
	}
	if f.Consent != nil {
		out.Consent = &oapi.ListConsentCondition{
			Channel: oapi.ConsentChannel(f.Consent.Channel), Status: oapi.ConsentStatus(f.Consent.Status),
		}
	}
	out.City, out.PostalPrefix = optional(f.City), optional(f.PostalPrefix)
	if f.DistrictID != nil {
		id := openapi_types.UUID(*f.DistrictID)
		out.DistrictId = &id
	}
	out.HasEmail, out.HasPhone = f.HasEmail, f.HasPhone
	if len(f.Fields) > 0 {
		fields := make([]oapi.ListFieldCondition, len(f.Fields))
		for i, c := range f.Fields {
			var v any
			_ = json.Unmarshal(c.Value, &v)
			fields[i] = oapi.ListFieldCondition{FieldId: openapi_types.UUID(c.FieldID), Value: v}
		}
		out.Fields = &fields
	}
	return out
}

func toAPIList(l List) oapi.List {
	assignees := make([]oapi.Teammate, len(l.Assignees))
	for i, a := range l.Assignees {
		assignees[i] = oapi.Teammate{Id: openapi_types.UUID(a.ID), DisplayName: a.DisplayName}
	}
	return oapi.List{
		Id: openapi_types.UUID(l.ID), Name: l.Name, Filter: toAPIListFilter(l.Filter), Assignees: assignees, AssigneesVersion: l.AssigneesVersion,
		CreatedAt: l.CreatedAt.UTC(), UpdatedAt: l.UpdatedAt.UTC(),
	}
}
