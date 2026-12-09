package contacts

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

// Handler implements the people, household and tag operations of
// oapi.StrictServerInterface.
//
// Expected failures are returned as typed responses with the standard
// error body, built by apierror.New so that it carries the request ID.
// Permission is checked before anything in the request is looked at, so a
// caller who may not do something learns nothing else.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser = errors.New("contacts: handler reached without an authenticated user")
	// errNoMembership means a tenant-scoped handler ran without the tenant
	// context middleware having run first: a wiring mistake, which fails
	// closed with a 500.
	errNoMembership = errors.New("contacts: handler reached without a resolved tenant")
)

// ListPeople lists the tenant's people.
func (h *Handler) ListPeople(ctx context.Context, req oapi.ListPeopleRequestObject) (oapi.ListPeopleResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListPeople400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	f := Filter{}
	if req.Params.TagId != nil {
		f.TagID = uuid.UUID(*req.Params.TagId)
	}
	if req.Params.Language != nil {
		l, ok := fromAPILanguage(*req.Params.Language)
		if !ok {
			return oapi.ListPeople400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "language")}, nil
		}
		f.Language = &l
	}

	page, next, err := h.service.ListPeople(ctx, user, m, f, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListPeople400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ListPeople200JSONResponse(toAPIPersonList(page, next)), nil
}

// SearchPeople searches the tenant's people.
func (h *Handler) SearchPeople(ctx context.Context, req oapi.SearchPeopleRequestObject) (oapi.SearchPeopleResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.SearchPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.SearchPeopleRequest
	if req.Body != nil {
		body = *req.Body
	}
	cursor, limit, ok := pageParams(body.Cursor, body.Limit)
	if !ok {
		return oapi.SearchPeople400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	f := Filter{Search: &body.Query}
	if body.TagId != nil {
		f.TagID = uuid.UUID(*body.TagId)
	}
	if body.Language != nil {
		l, ok := fromAPILanguage(*body.Language)
		if !ok {
			return oapi.SearchPeople422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx,
				invalid("language", "language must be en, fr or unknown."))}, nil
		}
		f.Language = &l
	}

	page, next, err := h.service.ListPeople(ctx, user, m, f, cursor, limit)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.SearchPeople422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrInvalidCursor):
		return oapi.SearchPeople400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.SearchPeople403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SearchPeople200JSONResponse(toAPIPersonList(page, next)), nil
}

// CreatePerson adds a person.
func (h *Handler) CreatePerson(ctx context.Context, req oapi.CreatePersonRequestObject) (oapi.CreatePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.CreatePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.CreatePersonRequest
	if req.Body != nil {
		body = *req.Body
	}
	in := PersonInput{
		FirstName: value(body.FirstName), LastName: value(body.LastName),
		Emails: value(body.Emails), Phones: fromAPIPhones(body.Phones), TagIDs: fromAPIIDs(body.TagIds),
		Address: fromAPIAddress(body.Address),
	}
	if body.Language != nil {
		l, ok := fromAPILanguage(*body.Language)
		if !ok {
			return oapi.CreatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx,
				invalid("language", "language must be en, fr or unknown."))}, nil
		}
		in.Language = l
	}
	if body.HouseholdId != nil {
		in.HouseholdID = uuid.UUID(*body.HouseholdId)
	}
	var invalidErr *InvalidError
	if in.Fields, err = fromAPIFieldValues(body.Fields); errors.As(err, &invalidErr) {
		return oapi.CreatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	}

	person, err := h.service.CreatePerson(ctx, user, m, in)
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreatePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreatePerson201JSONResponse(toAPIPerson(person)), nil
}

// GetPerson returns one person.
func (h *Handler) GetPerson(ctx context.Context, req oapi.GetPersonRequestObject) (oapi.GetPersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	person, err := h.service.GetPerson(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetPerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetPerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetPerson200JSONResponse(toAPIPerson(person)), nil
}

// UpdatePerson changes a person's details.
func (h *Handler) UpdatePerson(ctx context.Context, req oapi.UpdatePersonRequestObject) (oapi.UpdatePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.UpdatePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.UpdatePersonRequest
	if req.Body != nil {
		body = *req.Body
	}
	c := PersonChange{FirstName: body.FirstName, LastName: body.LastName, Emails: body.Emails}
	if body.Phones != nil {
		phones := fromAPIPhones(body.Phones)
		c.Phones = &phones
	}
	if body.TagIds != nil {
		ids := fromAPIIDs(body.TagIds)
		c.TagIDs = &ids
	}
	if body.Language != nil {
		l, ok := fromAPILanguage(*body.Language)
		if !ok {
			return oapi.UpdatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx,
				invalid("language", "language must be en, fr or unknown."))}, nil
		}
		c.Language = &l
	}
	var invalidErr *InvalidError
	if c.Fields, err = fromAPIFieldValues(body.Fields); errors.As(err, &invalidErr) {
		return oapi.UpdatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	}

	person, err := h.service.UpdatePerson(ctx, user, m, uuid.UUID(req.PersonId), c)
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdatePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdatePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdatePerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdatePerson200JSONResponse(toAPIPerson(person)), nil
}

// DeletePerson deletes a person, recoverably.
func (h *Handler) DeletePerson(ctx context.Context, req oapi.DeletePersonRequestObject) (oapi.DeletePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeletePerson(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeletePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeletePerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeletePerson204Response{}, nil
}

// RestorePerson undoes deleting a person.
func (h *Handler) RestorePerson(ctx context.Context, req oapi.RestorePersonRequestObject) (oapi.RestorePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	person, err := h.service.RestorePerson(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrMerged):
		return oapi.RestorePerson409JSONResponse{ConflictJSONResponse: conflict(ctx,
			"The person was merged into another and cannot be restored on their own.")}, nil
	case errors.Is(err, ErrErased):
		return oapi.RestorePerson409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.PersonErased,
			"The person has an email address or phone number of someone erased on request, so they cannot be restored."))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.RestorePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RestorePerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RestorePerson200JSONResponse(toAPIPerson(person)), nil
}

// MovePerson changes where one person lives.
func (h *Handler) MovePerson(ctx context.Context, req oapi.MovePersonRequestObject) (oapi.MovePersonResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.MovePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body oapi.MovePersonRequest
	if req.Body != nil {
		body = *req.Body
	}
	to := Where{Address: fromAPIAddress(body.Address)}
	if body.HouseholdId != nil {
		to.HouseholdID = uuid.UUID(*body.HouseholdId)
	}

	person, err := h.service.MovePerson(ctx, user, m, uuid.UUID(req.PersonId), to)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.MovePerson422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.MovePerson403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.MovePerson404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.MovePerson200JSONResponse(toAPIPerson(person)), nil
}

// GetHousehold returns a household and who lives there.
func (h *Handler) GetHousehold(ctx context.Context, req oapi.GetHouseholdRequestObject) (oapi.GetHouseholdResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	household, err := h.service.GetHousehold(ctx, user, m, uuid.UUID(req.HouseholdId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetHousehold403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetHousehold404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetHousehold200JSONResponse(toAPIHouseholdDetail(household)), nil
}

// UpdateHousehold changes a household's address, for everyone there.
func (h *Handler) UpdateHousehold(ctx context.Context, req oapi.UpdateHouseholdRequestObject) (oapi.UpdateHouseholdResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.UpdateHousehold403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var a Address
	if req.Body != nil {
		a = *fromAPIAddress(&req.Body.Address)
	}

	household, err := h.service.UpdateHousehold(ctx, user, m, uuid.UUID(req.HouseholdId), a)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateHousehold422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateHousehold403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateHousehold404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrConflict):
		return oapi.UpdateHousehold409JSONResponse{ConflictJSONResponse: conflict(ctx,
			"Another change to this address happened at the same time. Try again.")}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateHousehold200JSONResponse(toAPIHouseholdDetail(household)), nil
}

// ListTags lists the tenant's tags.
func (h *Handler) ListTags(ctx context.Context, req oapi.ListTagsRequestObject) (oapi.ListTagsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListTags403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListTags400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}

	page, next, err := h.service.ListTags(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListTags400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListTags403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.TagList{Data: make([]oapi.Tag, len(page))}
	for i, tag := range page {
		out.Data[i] = toAPITag(tag)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListTags200JSONResponse(out), nil
}

// CreateTag makes a tag.
func (h *Handler) CreateTag(ctx context.Context, req oapi.CreateTagRequestObject) (oapi.CreateTagResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.CreateTag403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var name string
	if req.Body != nil {
		name = req.Body.Name
	}

	tag, err := h.service.CreateTag(ctx, user, m, name)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateTag422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateTag403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrTagNameTaken):
		return oapi.CreateTag409JSONResponse{ConflictJSONResponse: tagNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateTag201JSONResponse(toAPITag(tag)), nil
}

// UpdateTag renames a tag.
func (h *Handler) UpdateTag(ctx context.Context, req oapi.UpdateTagRequestObject) (oapi.UpdateTagResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.TagManage) {
		return oapi.UpdateTag403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var name string
	if req.Body != nil {
		name = req.Body.Name
	}

	tag, err := h.service.RenameTag(ctx, user, m, uuid.UUID(req.TagId), name)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateTag422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateTag403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateTag404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrTagNameTaken):
		return oapi.UpdateTag409JSONResponse{ConflictJSONResponse: tagNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateTag200JSONResponse(toAPITag(tag)), nil
}

// DeleteTag deletes a tag.
func (h *Handler) DeleteTag(ctx context.Context, req oapi.DeleteTagRequestObject) (oapi.DeleteTagResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteTag(ctx, user, m, uuid.UUID(req.TagId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteTag403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteTag404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteTag204Response{}, nil
}

// userAndMembership returns the request's user and their membership of
// its tenant. Either missing is a wiring mistake and fails closed.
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

// pageParams reads a list request's cursor and limit. ok is false when the
// limit is out of range: an explicit limit must be between 1 and
// MaxPageSize, and only an absent one means the default (0).
func pageParams(cursor *string, limit *int32) (after string, size int, ok bool) {
	if cursor != nil {
		after = *cursor
	}
	if limit != nil {
		size = int(*limit)
		if size < 1 || size > MaxPageSize {
			return "", 0, false
		}
	}
	return after, size, true
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func invalidCursor(ctx context.Context) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))
}

func conflict(ctx context.Context, message string) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict, message))
}

func tagNameTaken(ctx context.Context) oapi.ConflictJSONResponse {
	return conflict(ctx, "The tenant already has a tag with that name.")
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}

func value[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func fromAPILanguage(l oapi.PersonLanguage) (Language, bool) {
	switch l {
	case oapi.PersonLanguageEn:
		return LanguageEnglish, true
	case oapi.PersonLanguageFr:
		return LanguageFrench, true
	case oapi.PersonLanguageUnknown:
		return LanguageUnknown, true
	default:
		return "", false
	}
}

func toAPILanguage(l Language) oapi.PersonLanguage {
	if l == LanguageUnknown {
		return oapi.PersonLanguageUnknown
	}
	return oapi.PersonLanguage(l)
}

func fromAPIPhones(phones *[]oapi.PhoneInput) []PhoneInput {
	if phones == nil {
		return nil
	}
	out := make([]PhoneInput, len(*phones))
	for i, p := range *phones {
		out[i] = PhoneInput{Number: p.Number}
		if p.Kind != nil {
			out[i].Kind = PhoneKind(*p.Kind)
		}
	}
	return out
}

func fromAPIIDs(ids *[]openapi_types.UUID) []uuid.UUID {
	if ids == nil {
		return nil
	}
	out := make([]uuid.UUID, len(*ids))
	for i, id := range *ids {
		out[i] = uuid.UUID(id)
	}
	return out
}

func fromAPIAddress(a *oapi.AddressInput) *Address {
	if a == nil {
		return nil
	}
	return &Address{
		Line1: a.Line1, Line2: value(a.Line2), City: a.City, Region: value(a.Region),
		PostalCode: value(a.PostalCode), Country: value(a.Country),
	}
}

func toAPIAddress(a Address) oapi.Address {
	return oapi.Address{
		Line1: a.Line1, Line2: optional(a.Line2), City: a.City, Region: optional(a.Region),
		PostalCode: optional(a.PostalCode), Country: a.Country,
	}
}

func toAPIHousehold(h Household) oapi.Household {
	return oapi.Household{
		Id: openapi_types.UUID(h.ID), Address: toAPIAddress(h.Address),
		// In UTC, as the contract says.
		CreatedAt: h.CreatedAt.UTC(), UpdatedAt: h.UpdatedAt.UTC(),
	}
}

func toAPIHouseholdDetail(h Household) oapi.HouseholdDetail {
	members := make([]oapi.HouseholdMember, len(h.Members))
	for i, member := range h.Members {
		members[i] = oapi.HouseholdMember{
			Id: openapi_types.UUID(member.ID), FirstName: member.FirstName, LastName: member.LastName,
		}
	}
	return oapi.HouseholdDetail{
		Id: openapi_types.UUID(h.ID), Address: toAPIAddress(h.Address), Members: members,
		CreatedAt: h.CreatedAt.UTC(), UpdatedAt: h.UpdatedAt.UTC(),
	}
}

func toAPIPerson(p Person) oapi.Person {
	phones := make([]oapi.Phone, len(p.Phones))
	for i, phone := range p.Phones {
		phones[i] = oapi.Phone{Number: phone.Number, Kind: oapi.PhoneKind(phone.Kind)}
	}
	tags := make([]oapi.TagSummary, len(p.Tags))
	for i, tag := range p.Tags {
		tags[i] = oapi.TagSummary{Id: openapi_types.UUID(tag.ID), Name: tag.Name}
	}
	out := oapi.Person{
		Id: openapi_types.UUID(p.ID), FirstName: p.FirstName, LastName: p.LastName,
		Language: toAPILanguage(p.Language), Emails: orEmpty(p.Emails), Phones: phones, Tags: tags,
		Consent: toAPIConsent(p.Consent), Fields: toAPIFieldValues(p.Fields),
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.Household != nil {
		h := toAPIHousehold(*p.Household)
		out.Household = &h
	}
	return out
}

func toAPIPersonList(page []Person, next string) oapi.PersonList {
	out := oapi.PersonList{Data: make([]oapi.Person, len(page))}
	for i, p := range page {
		out.Data[i] = toAPIPerson(p)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return out
}

func toAPITag(t Tag) oapi.Tag {
	return oapi.Tag{Id: openapi_types.UUID(t.ID), Name: t.Name, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC()}
}

// RecordAccessReport records that an access report on a person was made
// (decision 0042).
func (h *Handler) RecordAccessReport(ctx context.Context, req oapi.RecordAccessReportRequestObject) (oapi.RecordAccessReportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.RecordAccessReport(ctx, user, m, uuid.UUID(req.PersonId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RecordAccessReport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RecordAccessReport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RecordAccessReport204Response{}, nil
}
