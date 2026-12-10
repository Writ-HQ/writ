package memberships

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the membership operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("memberships: handler reached without an authenticated user")
	errNoMembership = errors.New("memberships: handler reached without a resolved tenant")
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

// ListMembershipTypes lists the workspace's membership types.
func (h *Handler) ListMembershipTypes(ctx context.Context, _ oapi.ListMembershipTypesRequestObject) (oapi.ListMembershipTypesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	types, err := h.service.ListTypes(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListMembershipTypes403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.MembershipTypeList{Data: make([]oapi.MembershipType, len(types))}
	for i, t := range types {
		out.Data[i] = TypeToAPI(t)
	}
	return oapi.ListMembershipTypes200JSONResponse(out), nil
}

// CreateMembershipType adds a membership type.
func (h *Handler) CreateMembershipType(ctx context.Context, req oapi.CreateMembershipTypeRequestObject) (oapi.CreateMembershipTypeResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in TypeInput
	if b := req.Body; b != nil {
		in = TypeInput{NameEN: b.NameEn, NameFR: b.NameFr, TermMonths: monthsOf(b.TermMonths), PriceCents: b.PriceCents}
	}
	t, err := h.service.CreateType(ctx, user, m, in)
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.As(err, &inv):
		return oapi.CreateMembershipType422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.As(err, &con):
		return oapi.CreateMembershipType409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateMembershipType403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateMembershipType201JSONResponse(TypeToAPI(t)), nil
}

// UpdateMembershipType replaces a membership type.
func (h *Handler) UpdateMembershipType(ctx context.Context, req oapi.UpdateMembershipTypeRequestObject) (oapi.UpdateMembershipTypeResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in TypeInput
	if b := req.Body; b != nil {
		in = TypeInput{NameEN: b.NameEn, NameFR: b.NameFr, TermMonths: monthsOf(b.TermMonths), PriceCents: b.PriceCents, Archived: b.Archived}
	}
	t, err := h.service.UpdateType(ctx, user, m, uuid.UUID(req.TypeId), in)
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.As(err, &inv):
		return oapi.UpdateMembershipType422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.As(err, &con):
		return oapi.UpdateMembershipType409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateMembershipType403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateMembershipType404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateMembershipType200JSONResponse(TypeToAPI(t)), nil
}

// ListMemberships lists memberships.
func (h *Handler) ListMemberships(ctx context.Context, req oapi.ListMembershipsRequestObject) (oapi.ListMembershipsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListMemberships400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	f := Filter{TypeID: idOf(p.TypeId), PersonID: idOf(p.PersonId)}
	if p.Status != nil {
		st := Status(*p.Status)
		switch st {
		case Pending, Active, Ending, Lapsed, Cancelled:
		default:
			return oapi.ListMemberships400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "status")}, nil
		}
		f.Status = &st
	}
	page, next, err := h.service.List(ctx, user, m, f, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListMemberships400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListMemberships403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.MembershipPage{Data: make([]oapi.Membership, len(page))}
	for i, ms := range page {
		out.Data[i] = ToAPI(ms)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListMemberships200JSONResponse(out), nil
}

// CreateMembership makes a person a member.
func (h *Handler) CreateMembership(ctx context.Context, req oapi.CreateMembershipRequestObject) (oapi.CreateMembershipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in New
	if b := req.Body; b != nil {
		in = New{PersonID: uuid.UUID(b.PersonId), TypeID: uuid.UUID(b.TypeId), StartsOn: dayOf(b.StartsOn), AmountCents: b.AmountCents}
		if b.PaidBy != nil {
			in.PaidBy = PaidBy(*b.PaidBy)
		}
		if b.Note != nil {
			in.Note = *b.Note
		}
	}
	ms, err := h.service.Create(ctx, user, m, in)
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.As(err, &inv):
		return oapi.CreateMembership422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.As(err, &con):
		return oapi.CreateMembership409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateMembership403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateMembership201JSONResponse(ToAPI(ms)), nil
}

// GetMembership returns a membership with its terms.
func (h *Handler) GetMembership(ctx context.Context, req oapi.GetMembershipRequestObject) (oapi.GetMembershipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := h.service.Get(ctx, user, m, uuid.UUID(req.MembershipId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetMembership403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetMembership404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetMembership200JSONResponse(ToAPI(ms)), nil
}

// DeleteMembership deletes a membership recorded by mistake.
func (h *Handler) DeleteMembership(ctx context.Context, req oapi.DeleteMembershipRequestObject) (oapi.DeleteMembershipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.Delete(ctx, user, m, uuid.UUID(req.MembershipId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteMembership403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteMembership404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteMembership204Response{}, nil
}

// RenewMembership records a renewal by hand.
func (h *Handler) RenewMembership(ctx context.Context, req oapi.RenewMembershipRequestObject) (oapi.RenewMembershipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var r Renewal
	if b := req.Body; b != nil {
		r = Renewal{PaidBy: PaidBy(b.PaidBy), AmountCents: b.AmountCents}
		if b.Note != nil {
			r.Note = *b.Note
		}
	}
	ms, err := h.service.Renew(ctx, user, m, uuid.UUID(req.MembershipId), r)
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.As(err, &inv):
		return oapi.RenewMembership422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.As(err, &con):
		return oapi.RenewMembership409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.RenewMembership403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RenewMembership404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RenewMembership200JSONResponse(ToAPI(ms)), nil
}

// CancelMembership cancels a membership.
func (h *Handler) CancelMembership(ctx context.Context, req oapi.CancelMembershipRequestObject) (oapi.CancelMembershipResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := h.service.Cancel(ctx, user, m, uuid.UUID(req.MembershipId))
	var con *ConflictError
	switch {
	case errors.As(err, &con):
		return oapi.CancelMembership409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CancelMembership403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CancelMembership404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CancelMembership200JSONResponse(ToAPI(ms)), nil
}

// RequestMembershipPayment makes a payment link for a membership.
func (h *Handler) RequestMembershipPayment(ctx context.Context, req oapi.RequestMembershipPaymentRequestObject) (oapi.RequestMembershipPaymentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	language := ""
	if b := req.Body; b != nil && b.Language != nil {
		language = string(*b.Language)
	}
	p, err := h.service.RequestPayment(ctx, user, m, uuid.UUID(req.MembershipId), language)
	var con *ConflictError
	switch {
	case err == nil:
		return oapi.RequestMembershipPayment201JSONResponse(payments.ToAPI(p)), nil
	case errors.As(err, &con):
		return oapi.RequestMembershipPayment409JSONResponse{ConflictJSONResponse: conflictBody(ctx, con)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.RequestMembershipPayment403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RequestMembershipPayment404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	}
	// The rest come from the payments module.
	status, body := payments.Problem(ctx, err)
	switch status {
	case http.StatusBadRequest:
		return oapi.RequestMembershipPayment400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
	case http.StatusForbidden:
		return oapi.RequestMembershipPayment403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case http.StatusNotFound:
		return oapi.RequestMembershipPayment404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	case http.StatusConflict:
		return oapi.RequestMembershipPayment409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.RequestMembershipPayment422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.RequestMembershipPayment503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
	}
	return nil, err
}

// TypeToAPI is a membership type as the API returns it.
func TypeToAPI(t Type) oapi.MembershipType {
	out := oapi.MembershipType{
		Id: openapi_types.UUID(t.ID), NameEn: t.NameEN, NameFr: t.NameFR, PriceCents: t.PriceCents, Archived: t.Archived,
		Members:   int32(t.Members), //nolint:gosec // a count of rows
		CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
	}
	if t.TermMonths != nil {
		n := oapi.MembershipTermMonths(*t.TermMonths) //nolint:gosec // one of Terms
		out.TermMonths = &n
	}
	return out
}

// ToAPI is a membership as the API returns it.
func ToAPI(ms Membership) oapi.Membership {
	out := oapi.Membership{
		Id: openapi_types.UUID(ms.ID), TypeId: openapi_types.UUID(ms.TypeID), Status: oapi.MembershipStatus(ms.Status),
		Person: oapi.MembershipPerson{
			Id: openapi_types.UUID(ms.Person.ID), FirstName: ms.Person.FirstName, LastName: ms.Person.LastName, Deleted: ms.Person.Deleted,
		},
		JoinedOn: date(ms.JoinedOn), EndsOn: date(ms.EndsOn), CancelledBy: teammate(ms.CancelledBy), MonthlyPayments: ms.MonthlyPayments,
		Terms: make([]oapi.MembershipTerm, len(ms.Terms)), CreatedAt: ms.CreatedAt.UTC(), UpdatedAt: ms.UpdatedAt.UTC(),
	}
	if ms.CancelledAt != nil {
		at := ms.CancelledAt.UTC()
		out.CancelledAt = &at
	}
	for i, t := range ms.Terms {
		out.Terms[i] = oapi.MembershipTerm{
			Id: openapi_types.UUID(t.ID), StartsOn: openapi_types.Date{Time: t.StartsOn}, EndsOn: date(t.EndsOn),
			PaidBy: oapi.MembershipPaidBy(t.PaidBy), AmountCents: t.AmountCents, Note: t.Note, RecordedBy: teammate(t.RecordedBy),
			CreatedAt: t.CreatedAt.UTC(),
		}
		if t.PaymentID != nil {
			id := openapi_types.UUID(*t.PaymentID)
			out.Terms[i].PaymentId = &id
		}
	}
	return out
}

// itemKinds is each TimelineKind as a timeline item's kind.
var itemKinds = map[TimelineKind]oapi.TimelineItemKind{
	Started:      oapi.TimelineItemKindMembershipStarted,
	Renewed:      oapi.TimelineItemKindMembershipRenewed,
	CancelledNow: oapi.TimelineItemKindMembershipCancelled,
}

// ItemKind is the kind of timeline item the entry is.
func (e TimelineEntry) ItemKind() oapi.TimelineItemKind { return itemKinds[e.Kind] }

// ToAPI is a timeline entry's membership as the API returns it.
func (e TimelineEntry) ToAPI() oapi.TimelineMembership {
	out := oapi.TimelineMembership{
		Id: openapi_types.UUID(e.MembershipID), TypeId: openapi_types.UUID(e.TypeID), NameEn: e.NameEN, NameFr: e.NameFR,
		StartsOn: date(e.StartsOn), EndsOn: date(e.EndsOn),
	}
	if e.PaidBy != nil {
		paid := oapi.MembershipPaidBy(*e.PaidBy)
		out.PaidBy = &paid
	}
	return out
}

func date(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func monthsOf(m *oapi.MembershipTermMonths) *int {
	if m == nil {
		return nil
	}
	n := int(*m)
	return &n
}

func idOf(id *openapi_types.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	u := uuid.UUID(*id)
	return &u
}

func dayOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return &t
}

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

func conflictBody(ctx context.Context, e *ConflictError) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict, e.Message))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func invalidCursor(ctx context.Context) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}
