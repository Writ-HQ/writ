package breaches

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

// Handler implements the breach operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("breaches: handler reached without an authenticated user")
	errNoMembership = errors.New("breaches: handler reached without a resolved tenant")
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

// ListBreaches lists the workspace's breaches.
func (h *Handler) ListBreaches(ctx context.Context, req oapi.ListBreachesRequestObject) (oapi.ListBreachesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	var cursor string
	if p.Cursor != nil {
		cursor = *p.Cursor
	}
	var limit int
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListBreaches400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	var status string
	if p.Status != nil {
		switch *p.Status {
		case oapi.BreachStatusOpen, oapi.BreachStatusClosed:
			status = string(*p.Status)
		default:
			return oapi.ListBreaches400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "status")}, nil
		}
	}
	page, next, err := h.service.List(ctx, user, m, status, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListBreaches400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListBreaches403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.BreachPage{Data: make([]oapi.Breach, len(page))}
	for i, b := range page {
		out.Data[i] = ToAPI(b)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListBreaches200JSONResponse(out), nil
}

// ReportBreach records a possible breach.
func (h *Handler) ReportBreach(ctx context.Context, req oapi.ReportBreachRequestObject) (oapi.ReportBreachResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in Report
	if b := req.Body; b != nil {
		in = Report{Title: b.Title, OccurredFrom: dayOf(b.OccurredFrom), OccurredTo: dayOf(b.OccurredTo), DiscoveredOn: dayOf(&b.DiscoveredOn)}
		if b.Circumstances != nil {
			in.Circumstances = *b.Circumstances
		}
	}
	b, err := h.service.Report(ctx, user, m, in)
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		return oapi.ReportBreach422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ReportBreach403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ReportBreach201JSONResponse(ToAPI(b)), nil
}

// GetBreach returns a breach.
func (h *Handler) GetBreach(ctx context.Context, req oapi.GetBreachRequestObject) (oapi.GetBreachResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b, err := h.service.Get(ctx, user, m, uuid.UUID(req.BreachId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetBreach403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetBreach404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetBreach200JSONResponse(ToAPI(b)), nil
}

// UpdateBreach records a step of a breach.
func (h *Handler) UpdateBreach(ctx context.Context, req oapi.UpdateBreachRequestObject) (oapi.UpdateBreachResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var p Patch
	if b := req.Body; b != nil {
		p = Patch{
			Title: b.Title, Circumstances: b.Circumstances, OccurredFrom: dayOf(b.OccurredFrom), OccurredTo: dayOf(b.OccurredTo),
			DiscoveredOn: dayOf(b.DiscoveredOn), InformationNotes: b.InformationNotes, PeopleCount: b.PeopleCount,
			PeopleCountExact: b.PeopleCountExact, Encrypted: (*string)(b.Encrypted), Recovered: (*string)(b.Recovered),
			Malicious: (*string)(b.Malicious), Sensitivity: (*string)(b.Sensitivity), MisuseLikelihood: (*string)(b.MisuseLikelihood),
			RealRisk: b.RealRisk, AssessmentNotes: b.AssessmentNotes, StepsTaken: b.StepsTaken,
			Commissioner: (*string)(b.Commissioner), CommissionerReportedOn: dayOf(b.CommissionerReportedOn),
			PeopleNotifiedOn: dayOf(b.PeopleNotifiedOn), ContactName: b.ContactName, ContactEmail: b.ContactEmail,
		}
		if b.ExportId != nil {
			id := uuid.UUID(*b.ExportId)
			p.ExportID = &id
		}
		if b.Information != nil {
			v := toStrings(*b.Information)
			p.Information = &v
		}
		if b.NotifiedHow != nil {
			v := toStrings(*b.NotifiedHow)
			p.NotifiedHow = &v
		}
		if b.Clear != nil {
			p.Clear = toStrings(*b.Clear)
		}
	}
	b, err := h.service.Update(ctx, user, m, uuid.UUID(req.BreachId), p)
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		return oapi.UpdateBreach422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateBreach403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateBreach404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrClosed):
		return oapi.UpdateBreach409JSONResponse{ConflictJSONResponse: closed(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateBreach200JSONResponse(ToAPI(b)), nil
}

// CloseBreach closes a breach.
func (h *Handler) CloseBreach(ctx context.Context, req oapi.CloseBreachRequestObject) (oapi.CloseBreachResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b, err := h.service.Close(ctx, user, m, uuid.UUID(req.BreachId))
	var inc *IncompleteError
	switch {
	case errors.As(err, &inc):
		details := make([]oapi.ErrorDetail, len(inc.Fields))
		for i, f := range inc.Fields {
			details[i] = apierror.Detail(f, apierror.DetailRequired, "Needed before the breach can be closed.")
		}
		return oapi.CloseBreach409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.BreachIncomplete, "The breach cannot be closed yet.", details...))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CloseBreach403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CloseBreach404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrClosed):
		return oapi.CloseBreach409JSONResponse{ConflictJSONResponse: closed(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CloseBreach200JSONResponse(ToAPI(b)), nil
}

// ReopenBreach opens a closed breach again.
func (h *Handler) ReopenBreach(ctx context.Context, req oapi.ReopenBreachRequestObject) (oapi.ReopenBreachResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b, err := h.service.Reopen(ctx, user, m, uuid.UUID(req.BreachId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ReopenBreach403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ReopenBreach404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrNotClosed):
		return oapi.ReopenBreach409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "The breach is open."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ReopenBreach200JSONResponse(ToAPI(b)), nil
}

// ListBreachEvents returns a breach's history.
func (h *Handler) ListBreachEvents(ctx context.Context, req oapi.ListBreachEventsRequestObject) (oapi.ListBreachEventsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	events, err := h.service.Events(ctx, user, m, uuid.UUID(req.BreachId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListBreachEvents403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListBreachEvents404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.BreachEventList{Data: make([]oapi.BreachEvent, len(events))}
	for i, e := range events {
		ps := make([]oapi.BreachPart, len(e.Parts))
		for j, p := range e.Parts {
			ps[j] = oapi.BreachPart(p)
		}
		out.Data[i] = oapi.BreachEvent{
			Id: openapi_types.UUID(e.ID), Action: oapi.BreachEventAction(e.Action), Parts: ps,
			Actor: teammate(e.Actor), CreatedAt: e.CreatedAt.UTC(),
		}
	}
	return oapi.ListBreachEvents200JSONResponse(out), nil
}

// ToAPI is a breach as the API returns it.
func ToAPI(b Breach) oapi.Breach {
	out := oapi.Breach{
		Id: openapi_types.UUID(b.ID), Number: b.Number, Title: b.Title, Status: oapi.BreachStatus(b.Status),
		Circumstances: b.Circumstances, OccurredFrom: date(b.OccurredFrom), OccurredTo: date(b.OccurredTo),
		DiscoveredOn: openapi_types.Date{Time: b.DiscoveredOn}, InformationNotes: b.InformationNotes,
		PeopleCount: b.PeopleCount, PeopleCountExact: b.PeopleCountExact,
		Encrypted: (*oapi.BreachAnswer)(b.Encrypted), Recovered: (*oapi.BreachAnswer)(b.Recovered),
		Malicious: (*oapi.BreachAnswer)(b.Malicious), Sensitivity: (*oapi.BreachLevel)(b.Sensitivity),
		MisuseLikelihood: (*oapi.BreachLevel)(b.MisuseLikelihood), RealRisk: b.RealRisk,
		AssessmentNotes: b.AssessmentNotes, AssessedBy: teammate(b.AssessedBy), AssessedAt: utc(b.AssessedAt),
		StepsTaken: b.StepsTaken, Commissioner: (*oapi.BreachCommissioner)(b.Commissioner),
		CommissionerReportedOn: date(b.CommissionerReportedOn), PeopleNotifiedOn: date(b.PeopleNotifiedOn),
		ContactName: b.ContactName, ContactEmail: b.ContactEmail, ReportedBy: teammate(b.ReportedBy),
		ClosedAt: utc(b.ClosedAt), ClosedBy: teammate(b.ClosedBy), CreatedAt: b.CreatedAt.UTC(), UpdatedAt: b.UpdatedAt.UTC(),
		Information: make([]oapi.BreachInformation, len(b.Information)), NotifiedHow: make([]oapi.BreachNotifiedHow, len(b.NotifiedHow)),
	}
	for i, v := range b.Information {
		out.Information[i] = oapi.BreachInformation(v)
	}
	for i, v := range b.NotifiedHow {
		out.NotifiedHow[i] = oapi.BreachNotifiedHow(v)
	}
	if e := b.Export; e != nil {
		x := &oapi.BreachExport{Id: openapi_types.UUID(e.ID), PeopleCount: e.PeopleCount, CreatedAt: e.CreatedAt.UTC(), CreatedBy: teammate(e.CreatedBy)}
		if e.ListID != nil {
			l := openapi_types.UUID(*e.ListID)
			x.ListId = &l
		}
		out.Export = x
	}
	return out
}

func toStrings[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func date(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func dayOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return &t
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func closed(ctx context.Context) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.BreachClosed, "The breach is closed: reopen it to change it."))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}
