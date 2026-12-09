package contacts

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The organisation and relationship operations (decision 0049).

// ListOrganisations lists the tenant's organisations.
func (h *Handler) ListOrganisations(ctx context.Context, req oapi.ListOrganisationsRequestObject) (oapi.ListOrganisationsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListOrganisations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListOrganisations400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListOrganisations(ctx, user, m, nil, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListOrganisations400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListOrganisations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ListOrganisations200JSONResponse(toAPIOrganisationList(page, next)), nil
}

// SearchOrganisations finds organisations by name.
func (h *Handler) SearchOrganisations(ctx context.Context, req oapi.SearchOrganisationsRequestObject) (oapi.SearchOrganisationsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.SearchOrganisations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.SearchOrganisationsRequest
	if req.Body != nil {
		body = *req.Body
	}
	cursor, limit, ok := pageParams(body.Cursor, body.Limit)
	if !ok {
		return oapi.SearchOrganisations400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListOrganisations(ctx, user, m, &body.Query, cursor, limit)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.SearchOrganisations422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrInvalidCursor):
		return oapi.SearchOrganisations400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.SearchOrganisations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SearchOrganisations200JSONResponse(toAPIOrganisationList(page, next)), nil
}

// CreateOrganisation adds an organisation.
func (h *Handler) CreateOrganisation(ctx context.Context, req oapi.CreateOrganisationRequestObject) (oapi.CreateOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.CreateOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	org, err := h.service.CreateOrganisation(ctx, user, m, fromAPIOrganisation(req.Body))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateOrganisation422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateOrganisation201JSONResponse(toAPIOrganisation(org)), nil
}

// GetOrganisation reads an organisation.
func (h *Handler) GetOrganisation(ctx context.Context, req oapi.GetOrganisationRequestObject) (oapi.GetOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	org, err := h.service.GetOrganisation(ctx, user, m, uuid.UUID(req.OrganisationId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetOrganisation200JSONResponse(toAPIOrganisation(org)), nil
}

// UpdateOrganisation replaces an organisation's details.
func (h *Handler) UpdateOrganisation(ctx context.Context, req oapi.UpdateOrganisationRequestObject) (oapi.UpdateOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.UpdateOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	org, err := h.service.UpdateOrganisation(ctx, user, m, uuid.UUID(req.OrganisationId), fromAPIOrganisation(req.Body))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateOrganisation422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateOrganisation200JSONResponse(toAPIOrganisation(org)), nil
}

// DeleteOrganisation deletes an organisation.
func (h *Handler) DeleteOrganisation(ctx context.Context, req oapi.DeleteOrganisationRequestObject) (oapi.DeleteOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteOrganisation(ctx, user, m, uuid.UUID(req.OrganisationId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteOrganisation204Response{}, nil
}

// ListOrganisationPeople lists the people linked to an organisation.
func (h *Handler) ListOrganisationPeople(ctx context.Context, req oapi.ListOrganisationPeopleRequestObject) (oapi.ListOrganisationPeopleResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListOrganisationPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListOrganisationPeople400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListOrganisationPeople(ctx, user, m, uuid.UUID(req.OrganisationId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListOrganisationPeople400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListOrganisationPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListOrganisationPeople404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.OrganisationPersonList{Data: make([]oapi.OrganisationPerson, len(page))}
	for i, p := range page {
		out.Data[i] = oapi.OrganisationPerson{
			LinkId: openapi_types.UUID(p.LinkID), Role: p.Role,
			Person: oapi.PersonName{Id: openapi_types.UUID(p.PersonID), FirstName: p.FirstName, LastName: p.LastName},
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListOrganisationPeople200JSONResponse(out), nil
}

// ListPersonOrganisations lists the organisations a person is linked to.
func (h *Handler) ListPersonOrganisations(ctx context.Context, req oapi.ListPersonOrganisationsRequestObject) (oapi.ListPersonOrganisationsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	links, err := h.service.PersonOrganisations(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListPersonOrganisations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListPersonOrganisations404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.PersonOrganisationList{Data: make([]oapi.PersonOrganisation, len(links))}
	for i, l := range links {
		out.Data[i] = toAPIPersonOrganisation(l)
	}
	return oapi.ListPersonOrganisations200JSONResponse(out), nil
}

// LinkPersonOrganisation links a person to an organisation.
func (h *Handler) LinkPersonOrganisation(ctx context.Context, req oapi.LinkPersonOrganisationRequestObject) (oapi.LinkPersonOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.LinkPersonOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.LinkOrganisationRequest
	if req.Body != nil {
		body = *req.Body
	}
	link, err := h.service.LinkOrganisation(ctx, user, m, uuid.UUID(req.PersonId), uuid.UUID(body.OrganisationId), value(body.Role))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.LinkPersonOrganisation422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.LinkPersonOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.LinkPersonOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAlreadyLinked):
		return oapi.LinkPersonOrganisation409JSONResponse{ConflictJSONResponse: conflict(ctx, "The person is already linked to the organisation.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.LinkPersonOrganisation201JSONResponse(toAPIPersonOrganisation(link)), nil
}

// UpdatePersonOrganisation changes a person's role at an organisation.
func (h *Handler) UpdatePersonOrganisation(ctx context.Context, req oapi.UpdatePersonOrganisationRequestObject) (oapi.UpdatePersonOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.UpdatePersonOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var role string
	if req.Body != nil {
		role = req.Body.Role
	}
	link, err := h.service.SetOrganisationRole(ctx, user, m, uuid.UUID(req.PersonId), uuid.UUID(req.LinkId), role)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdatePersonOrganisation422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdatePersonOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdatePersonOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdatePersonOrganisation200JSONResponse(toAPIPersonOrganisation(link)), nil
}

// UnlinkPersonOrganisation unlinks a person from an organisation.
func (h *Handler) UnlinkPersonOrganisation(ctx context.Context, req oapi.UnlinkPersonOrganisationRequestObject) (oapi.UnlinkPersonOrganisationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.UnlinkOrganisation(ctx, user, m, uuid.UUID(req.PersonId), uuid.UUID(req.LinkId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.UnlinkPersonOrganisation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UnlinkPersonOrganisation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UnlinkPersonOrganisation204Response{}, nil
}

// ListRelationships lists a person's relationships.
func (h *Handler) ListRelationships(ctx context.Context, req oapi.ListRelationshipsRequestObject) (oapi.ListRelationshipsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	rels, err := h.service.Relationships(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListRelationships403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListRelationships404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.RelationshipList{Data: make([]oapi.Relationship, len(rels))}
	for i, r := range rels {
		out.Data[i] = toAPIRelationship(r)
	}
	return oapi.ListRelationships200JSONResponse(out), nil
}

// AddRelationship relates two people.
func (h *Handler) AddRelationship(ctx context.Context, req oapi.AddRelationshipRequestObject) (oapi.AddRelationshipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.AddRelationship403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.AddRelationshipRequest
	if req.Body != nil {
		body = *req.Body
	}
	rel, err := h.service.Relate(ctx, user, m, uuid.UUID(req.PersonId), uuid.UUID(body.PersonId), RelationshipRole(body.Role))
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.AddRelationship422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.AddRelationship403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.AddRelationship404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAlreadyRelated):
		return oapi.AddRelationship409JSONResponse{ConflictJSONResponse: conflict(ctx, "The relationship is already recorded.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.AddRelationship201JSONResponse(toAPIRelationship(rel)), nil
}

// DeleteRelationship removes a relationship.
func (h *Handler) DeleteRelationship(ctx context.Context, req oapi.DeleteRelationshipRequestObject) (oapi.DeleteRelationshipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.EndRelationship(ctx, user, m, uuid.UUID(req.PersonId), uuid.UUID(req.RelationshipId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteRelationship403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteRelationship404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteRelationship204Response{}, nil
}

func fromAPIOrganisation(body *oapi.OrganisationRequest) OrganisationInput {
	if body == nil {
		return OrganisationInput{}
	}
	return OrganisationInput{
		Name: body.Name, Email: value(body.Email), Phone: value(body.Phone),
		Website: value(body.Website), Notes: value(body.Notes),
	}
}

func toAPIOrganisation(o Organisation) oapi.Organisation {
	return oapi.Organisation{
		Id: openapi_types.UUID(o.ID), Name: o.Name, Email: nullable(o.Email), Phone: nullable(o.Phone),
		Website: nullable(o.Website), Notes: o.Notes,
		CreatedAt: o.CreatedAt.UTC(), UpdatedAt: o.UpdatedAt.UTC(),
	}
}

func toAPIOrganisationList(page []Organisation, next string) oapi.OrganisationList {
	out := oapi.OrganisationList{Data: make([]oapi.Organisation, len(page))}
	for i, o := range page {
		out.Data[i] = toAPIOrganisation(o)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return out
}

func toAPIPersonOrganisation(l PersonOrganisation) oapi.PersonOrganisation {
	return oapi.PersonOrganisation{
		Id: openapi_types.UUID(l.ID), OrganisationId: openapi_types.UUID(l.OrganisationID),
		OrganisationName: l.OrganisationName, Role: l.Role,
	}
}

func toAPIRelationship(r Relationship) oapi.Relationship {
	return oapi.Relationship{
		Id:     openapi_types.UUID(r.ID),
		Role:   oapi.RelationshipRole(r.Role),
		Person: oapi.PersonName{Id: openapi_types.UUID(r.Other.ID), FirstName: r.Other.FirstName, LastName: r.Other.LastName},
	}
}
