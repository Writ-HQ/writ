package cases

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the case operations of oapi.StrictServerInterface.
// Permission is checked before anything in the request is looked at.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("cases: handler reached without an authenticated user")
	errNoMembership = errors.New("cases: handler reached without a resolved tenant")
)

// ListCases lists the tenant's cases.
func (h *Handler) ListCases(ctx context.Context, req oapi.ListCasesRequestObject) (oapi.ListCasesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCases403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListCases400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	f := Filter{
		Closed: p.Closed, Unassigned: value(p.Unassigned), NeedsAttention: value(p.NeedsAttention),
		AssigneeID: idOf(p.AssigneeId), PersonID: idOf(p.PersonId), TopicID: idOf(p.TopicId),
	}
	if p.Status != nil {
		status := Status(*p.Status)
		if validStatus(status) != nil {
			return oapi.ListCases400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "status")}, nil
		}
		f.Status = &status
	}

	page, next, err := h.service.ListCases(ctx, user, m, f, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCases400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCases403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseList{Data: make([]oapi.Case, len(page))}
	for i, c := range page {
		out.Data[i] = toAPICase(c)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCases200JSONResponse(out), nil
}

// CreateCase opens a case.
func (h *Handler) CreateCase(ctx context.Context, req oapi.CreateCaseRequestObject) (oapi.CreateCaseResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.CreateCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var in CaseInput
	if b := req.Body; b != nil {
		in = CaseInput{
			PersonID: uuid.UUID(b.PersonId), Summary: b.Summary, TopicID: idOf(b.TopicId), AssigneeID: idOf(b.AssigneeId),
			DueOn: dateOf(b.DueOn), Agency: value(b.Agency), AgencyContact: value(b.AgencyContact),
			AgencyReference: value(b.AgencyReference), ConsentToActOn: dateOf(b.ConsentToActOn),
		}
		if b.ConsentToAct != nil {
			in.ConsentToAct = ConsentToAct(*b.ConsentToAct)
		}
	}
	c, err := h.service.CreateCase(ctx, user, m, in)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateCase422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateCase201JSONResponse(toAPICase(c)), nil
}

// GetCase returns one case.
func (h *Handler) GetCase(ctx context.Context, req oapi.GetCaseRequestObject) (oapi.GetCaseResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.service.GetCase(ctx, user, m, uuid.UUID(req.CaseId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetCase404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetCase200JSONResponse(toAPICase(c)), nil
}

// UpdateCase changes a case.
func (h *Handler) UpdateCase(ctx context.Context, req oapi.UpdateCaseRequestObject) (oapi.UpdateCaseResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.UpdateCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var c CaseChange
	if b := req.Body; b != nil {
		c = CaseChange{
			Summary: b.Summary, Agency: b.Agency, AgencyContact: b.AgencyContact, AgencyReference: b.AgencyReference,
			DueOn: dateOf(b.DueOn), ConsentToActOn: dateOf(b.ConsentToActOn),
		}
		if b.Status != nil {
			status := Status(*b.Status)
			c.Status = &status
		}
		if b.TopicId != nil {
			id := uuid.UUID(*b.TopicId)
			c.TopicID = &id
		}
		if b.AssigneeId != nil {
			id := uuid.UUID(*b.AssigneeId)
			c.AssigneeID = &id
		}
		if b.ConsentToAct != nil {
			kind := ConsentToAct(*b.ConsentToAct)
			c.ConsentToAct = &kind
		}
		if b.Clear != nil {
			for _, field := range *b.Clear {
				c.Clear = append(c.Clear, string(field))
			}
		}
	}
	out, err := h.service.UpdateCase(ctx, user, m, uuid.UUID(req.CaseId), c)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateCase422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateCase404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateCase200JSONResponse(toAPICase(out)), nil
}

// DeleteCase deletes a case, recoverably.
func (h *Handler) DeleteCase(ctx context.Context, req oapi.DeleteCaseRequestObject) (oapi.DeleteCaseResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteCase(ctx, user, m, uuid.UUID(req.CaseId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteCase404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteCase204Response{}, nil
}

// RestoreCase undoes deleting a case.
func (h *Handler) RestoreCase(ctx context.Context, req oapi.RestoreCaseRequestObject) (oapi.RestoreCaseResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.service.RestoreCase(ctx, user, m, uuid.UUID(req.CaseId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RestoreCase403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RestoreCase404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RestoreCase200JSONResponse(toAPICase(c)), nil
}

// ListCaseNotes lists a case's notes.
func (h *Handler) ListCaseNotes(ctx context.Context, req oapi.ListCaseNotesRequestObject) (oapi.ListCaseNotesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCaseNotes403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCaseNotes400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListNotes(ctx, user, m, uuid.UUID(req.CaseId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCaseNotes400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCaseNotes403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListCaseNotes404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseNoteList{Data: make([]oapi.CaseNote, len(page))}
	for i, n := range page {
		out.Data[i] = toAPINote(n)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCaseNotes200JSONResponse(out), nil
}

// AddCaseNote adds a note to a case.
func (h *Handler) AddCaseNote(ctx context.Context, req oapi.AddCaseNoteRequestObject) (oapi.AddCaseNoteResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.AddCaseNote403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var body string
	if req.Body != nil {
		body = req.Body.Body
	}
	n, err := h.service.AddNote(ctx, user, m, uuid.UUID(req.CaseId), body)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.AddCaseNote422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.AddCaseNote403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.AddCaseNote404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.AddCaseNote201JSONResponse(toAPINote(n)), nil
}

// ListCaseHistory lists a case's history.
func (h *Handler) ListCaseHistory(ctx context.Context, req oapi.ListCaseHistoryRequestObject) (oapi.ListCaseHistoryResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCaseHistory403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCaseHistory400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.History(ctx, user, m, uuid.UUID(req.CaseId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCaseHistory400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCaseHistory403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListCaseHistory404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseEventList{Data: make([]oapi.CaseEvent, len(page))}
	for i, e := range page {
		out.Data[i] = toAPIEvent(e)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCaseHistory200JSONResponse(out), nil
}

// ListCaseTopics lists the tenant's case topics.
func (h *Handler) ListCaseTopics(ctx context.Context, req oapi.ListCaseTopicsRequestObject) (oapi.ListCaseTopicsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCaseTopics403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCaseTopics400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListTopics(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCaseTopics400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCaseTopics403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseTopicList{Data: make([]oapi.CaseTopic, len(page))}
	for i, t := range page {
		out.Data[i] = toAPITopic(t)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCaseTopics200JSONResponse(out), nil
}

// CreateCaseTopic makes a case topic.
func (h *Handler) CreateCaseTopic(ctx context.Context, req oapi.CreateCaseTopicRequestObject) (oapi.CreateCaseTopicResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.CreateCaseTopic403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var name string
	if req.Body != nil {
		name = req.Body.Name
	}
	t, err := h.service.CreateTopic(ctx, user, m, name)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateCaseTopic422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateCaseTopic403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrTopicNameTaken):
		return oapi.CreateCaseTopic409JSONResponse{ConflictJSONResponse: topicNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateCaseTopic201JSONResponse(toAPITopic(t)), nil
}

// UpdateCaseTopic renames a case topic.
func (h *Handler) UpdateCaseTopic(ctx context.Context, req oapi.UpdateCaseTopicRequestObject) (oapi.UpdateCaseTopicResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.TopicManage) {
		return oapi.UpdateCaseTopic403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var name string
	if req.Body != nil {
		name = req.Body.Name
	}
	t, err := h.service.RenameTopic(ctx, user, m, uuid.UUID(req.TopicId), name)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UpdateCaseTopic422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateCaseTopic403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateCaseTopic404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrTopicNameTaken):
		return oapi.UpdateCaseTopic409JSONResponse{ConflictJSONResponse: topicNameTaken(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateCaseTopic200JSONResponse(toAPITopic(t)), nil
}

// DeleteCaseTopic deletes a case topic.
func (h *Handler) DeleteCaseTopic(ctx context.Context, req oapi.DeleteCaseTopicRequestObject) (oapi.DeleteCaseTopicResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteTopic(ctx, user, m, uuid.UUID(req.TopicId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteCaseTopic403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteCaseTopic404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteCaseTopic204Response{}, nil
}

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
// limit is out of range.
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

func topicNameTaken(ctx context.Context) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict, "The tenant already has a topic with that name."))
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

func idOf(id *openapi_types.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return uuid.UUID(*id)
}

func dateOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := day(d.Time)
	return &t
}

func apiDate(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: day(*t)}
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func toAPICase(c Case) oapi.Case {
	out := oapi.Case{
		Id: openapi_types.UUID(c.ID), Number: c.Number,
		Person: oapi.CasePerson{
			Id: openapi_types.UUID(c.Person.ID), FirstName: c.Person.FirstName, LastName: c.Person.LastName,
			Deleted: c.Person.Deleted,
		},
		Summary: c.Summary, Status: oapi.CaseStatus(c.Status), Assignee: teammate(c.Assignee), DueOn: apiDate(c.DueOn),
		Agency: optional(c.Agency), AgencyContact: optional(c.AgencyContact), AgencyReference: optional(c.AgencyReference),
		ConsentToAct: oapi.ConsentToAct(c.ConsentToAct), ConsentToActOn: apiDate(c.ConsentToActOn),
		ClosedAt: utc(c.ClosedAt), LastActivityAt: c.LastActivityAt.UTC(), NeedsAttention: c.NeedsAttention,
		CreatedBy: teammate(c.CreatedBy), CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
	}
	if c.Topic != nil {
		out.Topic = &oapi.CaseTopicSummary{Id: openapi_types.UUID(c.Topic.ID), Name: c.Topic.Name}
	}
	return out
}

func toAPINote(n Note) oapi.CaseNote {
	return oapi.CaseNote{Id: openapi_types.UUID(n.ID), Body: n.Body, Author: teammate(n.Author), CreatedAt: n.CreatedAt.UTC()}
}

func toAPIEvent(e Event) oapi.CaseEvent {
	changes := make(map[string]oapi.CaseFieldChange, len(e.Changes))
	for field, c := range e.Changes {
		changes[field] = oapi.CaseFieldChange{From: c.From, To: c.To}
	}
	return oapi.CaseEvent{
		Id: openapi_types.UUID(e.ID), Action: oapi.CaseEventAction(e.Action), Actor: teammate(e.Actor),
		Changes: changes, CreatedAt: e.CreatedAt.UTC(),
	}
}

func toAPITopic(t Topic) oapi.CaseTopic {
	return oapi.CaseTopic{Id: openapi_types.UUID(t.ID), Name: t.Name, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC()}
}
