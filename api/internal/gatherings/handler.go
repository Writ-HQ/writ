package gatherings

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the event operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("gatherings: handler reached without an authenticated user")
	errNoMembership = errors.New("gatherings: handler reached without a resolved tenant")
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

// problem turns an error from the service into a status and body. A
// status of 0 means the error was unexpected and is returned as it is.
func problem(ctx context.Context, err error) (int, oapi.Error) {
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.Is(err, ErrInvalidCursor):
		return http.StatusBadRequest, apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
	case errors.Is(err, ErrFull):
		return http.StatusConflict, apierror.New(ctx, apierror.EventFull, "No place is left at the event.")
	case errors.Is(err, ErrNoSettings):
		return http.StatusConflict, apierror.New(ctx, apierror.MailSettingsRequired,
			"Set the workspace's mail settings first: a public event's page says who is asking, and its emails go in the workspace's name.")
	case errors.Is(err, ErrMailOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Email is not set up on this server.")
	case errors.As(err, &con):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, con.Message)
	case errors.As(err, &inv):
		code := apierror.DetailInvalid
		if inv.Required {
			code = apierror.DetailRequired
		}
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(inv.Field, code, inv.Message))
	}
	return 0, oapi.Error{}
}

func badParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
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

// ---- Events ----

// ListEvents lists the workspace's events, upcoming or past.
func (h *Handler) ListEvents(ctx context.Context, req oapi.ListEventsRequestObject) (oapi.ListEventsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	when := Upcoming
	if p.When != nil {
		if !p.When.Valid() {
			return oapi.ListEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "when"))}, nil
		}
		when = When(*p.When)
	}
	page, next, err := h.service.ListEvents(ctx, user, m, when, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListEvents403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.EventPage{Data: make([]oapi.Event, len(page))}
	for i, e := range page {
		out.Data[i] = eventToAPI(e)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListEvents200JSONResponse(out), nil
}

// CreateEvent adds an event.
func (h *Handler) CreateEvent(ctx context.Context, req oapi.CreateEventRequestObject) (oapi.CreateEventResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.CreateEvent400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	e, err := h.service.CreateEvent(ctx, user, m, eventInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateEvent403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CreateEvent409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateEvent422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateEvent201JSONResponse(eventToAPI(e)), nil
}

// GetEvent returns an event.
func (h *Handler) GetEvent(ctx context.Context, req oapi.GetEventRequestObject) (oapi.GetEventResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.service.GetEvent(ctx, user, m, uuid.UUID(req.EventId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetEvent403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetEvent200JSONResponse(eventToAPI(e)), nil
}

// UpdateEvent changes an event.
func (h *Handler) UpdateEvent(ctx context.Context, req oapi.UpdateEventRequestObject) (oapi.UpdateEventResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.UpdateEvent400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	e, err := h.service.UpdateEvent(ctx, user, m, uuid.UUID(req.EventId), eventInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateEvent403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateEvent409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateEvent422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateEvent200JSONResponse(eventToAPI(e)), nil
}

// CancelEvent cancels an event.
func (h *Handler) CancelEvent(ctx context.Context, req oapi.CancelEventRequestObject) (oapi.CancelEventResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	notify := req.Body != nil && req.Body.Notify
	e, err := h.service.CancelEvent(ctx, user, m, uuid.UUID(req.EventId), notify)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CancelEvent403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.CancelEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CancelEvent409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CancelEvent200JSONResponse(eventToAPI(e)), nil
}

// DeleteEvent deletes an event.
func (h *Handler) DeleteEvent(ctx context.Context, req oapi.DeleteEventRequestObject) (oapi.DeleteEventResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteEvent(ctx, user, m, uuid.UUID(req.EventId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteEvent403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteEvent204Response{}, nil
}

// ---- Answers ----

// ListEventRsvps lists who answered an event.
func (h *Handler) ListEventRsvps(ctx context.Context, req oapi.ListEventRsvpsRequestObject) (oapi.ListEventRsvpsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	rsvps, err := h.service.ListRSVPs(ctx, user, m, uuid.UUID(req.EventId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListEventRsvps403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListEventRsvps404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.EventRsvpList{Data: make([]oapi.EventRsvp, len(rsvps))}
	for i, r := range rsvps {
		out.Data[i] = rsvpToAPI(r)
	}
	return oapi.ListEventRsvps200JSONResponse(out), nil
}

// CreateEventRsvp puts one of the workspace's people on an event.
func (h *Handler) CreateEventRsvp(ctx context.Context, req oapi.CreateEventRsvpRequestObject) (oapi.CreateEventRsvpResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return oapi.CreateEventRsvp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	r, err := h.service.CreateRSVP(ctx, user, m, uuid.UUID(req.EventId), uuid.UUID(b.PersonId), b.Waitlist != nil && *b.Waitlist)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateEventRsvp403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.CreateEventRsvp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CreateEventRsvp409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateEventRsvp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateEventRsvp201JSONResponse(rsvpToAPI(r)), nil
}

// UpdateEventRsvp changes where an answer stands: checking in included.
func (h *Handler) UpdateEventRsvp(ctx context.Context, req oapi.UpdateEventRsvpRequestObject) (oapi.UpdateEventRsvpResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil || !req.Body.Status.Valid() {
		return oapi.UpdateEventRsvp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "status"))}, nil
	}
	r, err := h.service.UpdateRSVP(ctx, user, m, uuid.UUID(req.EventId), uuid.UUID(req.RsvpId), Status(req.Body.Status))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateEventRsvp403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateEventRsvp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateEventRsvp409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateEventRsvp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateEventRsvp200JSONResponse(rsvpToAPI(r)), nil
}

// ListPersonEvents lists a person's answers to events.
func (h *Handler) ListPersonEvents(ctx context.Context, req oapi.ListPersonEventsRequestObject) (oapi.ListPersonEventsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListPersonEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	page, next, err := h.service.PersonEvents(ctx, user, m, uuid.UUID(req.PersonId), cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListPersonEvents400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListPersonEvents403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.PersonEventPage{Data: make([]oapi.PersonEvent, len(page))}
	for i, e := range page {
		out.Data[i] = oapi.PersonEvent{
			Id: openapi_types.UUID(e.ID), EventId: openapi_types.UUID(e.EventID), TitleEn: e.TitleEN, TitleFr: e.TitleFR,
			StartsAt: e.StartsAt.UTC(), EndsAt: e.EndsAt.UTC(), Status: oapi.EventRsvpStatus(e.Status), Source: oapi.EventRsvpSource(e.Source),
			EventCancelled: e.EventCancelled, EventDeleted: e.EventDeleted, CreatedAt: e.CreatedAt.UTC(),
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListPersonEvents200JSONResponse(out), nil
}

// ---- The public pages ----

// GetPublicEvent returns what an event's page shows.
func (h *Handler) GetPublicEvent(ctx context.Context, req oapi.GetPublicEventRequestObject) (oapi.GetPublicEventResponseObject, error) {
	e, err := h.service.PublicEvent(ctx, req.Params.Key)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetPublicEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetPublicEvent200JSONResponse{
		Key: e.Key, TitleEn: e.TitleEN, TitleFr: e.TitleFR, DescriptionEn: e.DescriptionEN, DescriptionFr: e.DescriptionFR,
		Place: e.Place, StartsAt: e.StartsAt.UTC(), EndsAt: e.EndsAt.UTC(), Online: e.Online, TimeZone: e.TimeZone,
		PlacesLeft: e.PlacesLeft, Cancelled: e.Cancelled,
		Organisation: oapi.SignupOrganisation{Name: e.Organisation.Name, PostalAddress: e.Organisation.PostalAddress, Email: e.Organisation.Email},
	}, nil
}

// RsvpToEvent answers an event from its page.
func (h *Handler) RsvpToEvent(ctx context.Context, req oapi.RsvpToEventRequestObject) (oapi.RsvpToEventResponseObject, error) {
	b := req.Body
	if b == nil {
		return oapi.RsvpToEvent400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	err := h.service.RSVP(ctx, req.Params.Key, Request{
		FirstName: b.FirstName, LastName: deref(b.LastName), Email: b.Email, Language: string(b.Language),
		KeepInformed: b.KeepInformed != nil && *b.KeepInformed, Website: deref(b.Website),
	})
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.RsvpToEvent404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.RsvpToEvent409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.RsvpToEvent422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.RsvpToEvent503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RsvpToEvent202Response{}, nil
}

// GetEventRsvpConfirmation says what a confirmation link is for,
// changing nothing.
func (h *Handler) GetEventRsvpConfirmation(ctx context.Context, req oapi.GetEventRsvpConfirmationRequestObject) (oapi.GetEventRsvpConfirmationResponseObject, error) {
	c, err := h.service.LookUpConfirmation(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetEventRsvpConfirmation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetEventRsvpConfirmation200JSONResponse(confirmationToAPI(c)), nil
}

// ConfirmEventRsvp follows a confirmation link.
func (h *Handler) ConfirmEventRsvp(ctx context.Context, req oapi.ConfirmEventRsvpRequestObject) (oapi.ConfirmEventRsvpResponseObject, error) {
	c, err := h.service.Confirm(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.ConfirmEventRsvp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.ConfirmEventRsvp200JSONResponse(confirmationToAPI(c)), nil
}

// ---- Conversions ----

func eventInput(b *oapi.EventInput) Input {
	return Input{
		Details: Details{
			TitleEN: b.TitleEn, TitleFR: b.TitleFr, DescriptionEN: deref(b.DescriptionEn), DescriptionFR: deref(b.DescriptionFr),
			Place: deref(b.Place), StartsAt: b.StartsAt, EndsAt: b.EndsAt,
		},
		OnlineURL: deref(b.OnlineUrl), Capacity: b.Capacity, Public: b.Public != nil && *b.Public,
	}
}

func eventToAPI(e Event) oapi.Event {
	out := oapi.Event{
		Id: openapi_types.UUID(e.ID), TitleEn: e.TitleEN, TitleFr: e.TitleFR, DescriptionEn: e.DescriptionEN, DescriptionFr: e.DescriptionFR,
		Place: e.Place, OnlineUrl: e.OnlineURL, StartsAt: e.StartsAt.UTC(), EndsAt: e.EndsAt.UTC(), Capacity: e.Capacity, Public: e.Public,
		PublicKey: e.PublicKey, Going: e.Going, Waitlisted: e.Waitlisted, CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
	if e.CancelledAt != nil {
		out.CancelledAt = new(e.CancelledAt.UTC())
	}
	return out
}

func rsvpToAPI(r RSVP) oapi.EventRsvp {
	out := oapi.EventRsvp{
		Id: openapi_types.UUID(r.ID), EventId: openapi_types.UUID(r.EventID),
		Person: oapi.VolunteerPerson{
			Id: openapi_types.UUID(r.Person.ID), FirstName: r.Person.FirstName, LastName: r.Person.LastName, Deleted: r.Person.Deleted,
		},
		Status: oapi.EventRsvpStatus(r.Status), Source: oapi.EventRsvpSource(r.Source),
		AddedBy: teammateToAPI(r.AddedBy), StatusChangedBy: teammateToAPI(r.StatusChangedBy), CreatedAt: r.CreatedAt.UTC(),
	}
	if r.StatusChangedAt != nil {
		out.StatusChangedAt = new(r.StatusChangedAt.UTC())
	}
	if r.PromotedAt != nil {
		out.PromotedAt = new(r.PromotedAt.UTC())
	}
	return out
}

func teammateToAPI(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func confirmationToAPI(c Confirmation) oapi.EventRsvpConfirmation {
	return oapi.EventRsvpConfirmation{
		OrganisationName: c.OrganisationName, Title: c.Title, Place: c.Place, StartsAt: c.StartsAt.UTC(), EndsAt: c.EndsAt.UTC(),
		TimeZone: c.TimeZone, Language: oapi.EventRsvpConfirmationLanguage(c.Language), Status: oapi.EventRsvpConfirmationStatus(c.Status),
	}
}
