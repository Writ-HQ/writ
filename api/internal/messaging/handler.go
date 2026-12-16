package messaging

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the mailing and unsubscribe operations of
// oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("messaging: handler reached without an authenticated user")
	errNoMembership = errors.New("messaging: handler reached without a resolved tenant")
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
	var invalidErr *InvalidError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.Is(err, ErrInvalidCursor):
		return http.StatusBadRequest, apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
	case errors.As(err, &invalidErr):
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(invalidErr.Field, apierror.DetailInvalid, invalidErr.Message))
	case errors.Is(err, ErrMailOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Email is not set up on this server.")
	case errors.Is(err, ErrNoSettings):
		return http.StatusConflict, apierror.New(ctx, apierror.MailSettingsRequired,
			"Set who the tenant's email is from, and its postal address, before sending.")
	case errors.Is(err, ErrNoRecipients):
		return http.StatusConflict, apierror.New(ctx, apierror.NoRecipients, "No one in the audience can be emailed.")
	case errors.Is(err, ErrAudienceTooSmall):
		return http.StatusConflict, apierror.New(ctx, apierror.AudienceTooSmall,
			"A subject test needs an audience of at least 1,000 people.")
	case errors.Is(err, ErrNotTesting):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The mailing is not waiting for a winner.")
	case errors.Is(err, ErrTestBusy):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The test groups are still being sent.")
	case errors.Is(err, ErrNotDraft):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The mailing has been sent, so it cannot change.")
	case errors.Is(err, ErrNotScheduled):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The mailing is not scheduled.")
	case errors.Is(err, ErrNotSending):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The mailing is not being sent.")
	case errors.Is(err, ErrNoFiles):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "File storage is not set up on this server.")
	case errors.Is(err, ErrNoAddress):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "Your account has no verified email address to send a test to.")
	case errors.Is(err, ErrDomainUnavailable):
		return http.StatusConflict, apierror.New(ctx, apierror.DomainUnavailable, "This domain cannot be used.")
	case errors.Is(err, ErrHasDomain):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "The workspace has a sending domain already; remove it first.")
	case errors.Is(err, ErrCountTooSlow):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ServiceUnavailable, "Counting the audience took too long; try again later.")
	}
	return 0, oapi.Error{}
}

func invalidParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
}

// GetMailSettings returns the tenant's mail settings.
func (h *Handler) GetMailSettings(ctx context.Context, _ oapi.GetMailSettingsRequestObject) (oapi.GetMailSettingsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.service.GetSettings(ctx, user, m)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetMailSettings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetMailSettings200JSONResponse(toAPISettings(s, h.service.ClicksCounted())), nil
}

// PutMailSettings sets the tenant's mail settings.
func (h *Handler) PutMailSettings(ctx context.Context, req oapi.PutMailSettingsRequestObject) (oapi.PutMailSettingsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailSettingsManage) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.PutMailSettings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.PutMailSettings400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	s, err := h.service.PutSettings(ctx, user, m, Settings{
		FromName: req.Body.FromName, ReplyTo: req.Body.ReplyTo, PostalAddress: req.Body.PostalAddress,
	})
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.PutMailSettings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.PutMailSettings422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.PutMailSettings200JSONResponse(toAPISettings(&s, h.service.ClicksCounted())), nil
}

// ListMailings lists the tenant's mailings.
func (h *Handler) ListMailings(ctx context.Context, req oapi.ListMailingsRequestObject) (oapi.ListMailingsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.ListMailings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	cursor := ""
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListMailings400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
		}
	}
	page, next, err := h.service.List(ctx, user, m, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListMailings400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListMailings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.MailingPage{Data: make([]oapi.Mailing, len(page))}
	for i, ml := range page {
		out.Data[i] = toAPIMailing(ml)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListMailings200JSONResponse(out), nil
}

// CreateMailing writes a draft.
func (h *Handler) CreateMailing(ctx context.Context, req oapi.CreateMailingRequestObject) (oapi.CreateMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.CreateMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.CreateMailing400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	d := Draft{
		Name: req.Body.Name, EN: fromAPIContent(req.Body.En), FR: fromAPIContent(req.Body.Fr), RequireOptIn: true,
		TemplateID: fromAPITemplateID(req.Body.TemplateId), Test: fromAPITest(req.Body.AbTest),
	}
	if req.Body.ListId != nil {
		d.ListID = *req.Body.ListId
	}
	if req.Body.RequireOptIn != nil {
		d.RequireOptIn = *req.Body.RequireOptIn
	}
	ml, err := h.service.Create(ctx, user, m, d)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateMailing201JSONResponse(toAPIMailing(ml)), nil
}

// GetMailing returns one mailing.
func (h *Handler) GetMailing(ctx context.Context, req oapi.GetMailingRequestObject) (oapi.GetMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.Get(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetMailing200JSONResponse(toAPIMailing(ml)), nil
}

// UpdateMailing changes a draft.
func (h *Handler) UpdateMailing(ctx context.Context, req oapi.UpdateMailingRequestObject) (oapi.UpdateMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.UpdateMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.UpdateMailing400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	p := Patch{Name: b.Name, EN: fromAPIContent(b.En), FR: fromAPIContent(b.Fr), RequireOptIn: b.RequireOptIn, Test: fromAPITest(b.AbTest)}
	if b.PictureAlt != nil {
		p.PictureAltEN, p.PictureAltFR = b.PictureAlt.En, b.PictureAlt.Fr
	}
	if b.ListId != nil {
		id := uuid.UUID(*b.ListId)
		p.ListID = &id
	}
	if b.Clear != nil {
		for _, f := range *b.Clear {
			switch f {
			case oapi.MailingClearableFieldEn:
				p.ClearEN = true
			case oapi.MailingClearableFieldFr:
				p.ClearFR = true
			case oapi.MailingClearableFieldListId:
				p.ClearList = true
			case oapi.MailingClearableFieldAbTest:
				p.ClearTest = true
			default:
				_, body := problem(ctx, invalid("clear", "clear names a field that cannot be cleared."))
				return oapi.UpdateMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
			}
		}
	}
	ml, err := h.service.Update(ctx, user, m, req.MailingId, p)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateMailing200JSONResponse(toAPIMailing(ml)), nil
}

// DeleteMailing deletes a draft.
func (h *Handler) DeleteMailing(ctx context.Context, req oapi.DeleteMailingRequestObject) (oapi.DeleteMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.Delete(ctx, user, m, req.MailingId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.DeleteMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteMailing204Response{}, nil
}

// SendMailing sends a draft.
func (h *Handler) SendMailing(ctx context.Context, req oapi.SendMailingRequestObject) (oapi.SendMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.Send(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SendMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SendMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.SendMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SendMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SendMailing503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SendMailing202JSONResponse(toAPIMailing(ml)), nil
}

// ScheduleMailing sets a draft to be sent later (decision 0058).
func (h *Handler) ScheduleMailing(ctx context.Context, req oapi.ScheduleMailingRequestObject) (oapi.ScheduleMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.Schedule(ctx, user, m, req.MailingId, req.Body.SendAt)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ScheduleMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ScheduleMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ScheduleMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ScheduleMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ScheduleMailing503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ScheduleMailing200JSONResponse(toAPIMailing(ml)), nil
}

// UnscheduleMailing returns a scheduled mailing to draft.
func (h *Handler) UnscheduleMailing(ctx context.Context, req oapi.UnscheduleMailingRequestObject) (oapi.UnscheduleMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.Unschedule(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UnscheduleMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UnscheduleMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UnscheduleMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UnscheduleMailing200JSONResponse(toAPIMailing(ml)), nil
}

// GetMailingAudience counts who a draft would go to now.
func (h *Handler) GetMailingAudience(ctx context.Context, req oapi.GetMailingAudienceRequestObject) (oapi.GetMailingAudienceResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.Audience(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetMailingAudience403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetMailingAudience404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.GetMailingAudience409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.GetMailingAudience422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.GetMailingAudience503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.GetMailingAudience200JSONResponse{
		Count: int32(a.Count), En: int32(a.EN), Fr: int32(a.FR), Both: int32(a.Both), //nolint:gosec // bounded by the tenant's people
	}
	if a.TestGroup != nil {
		out.TestGroup = ptr(int32(*a.TestGroup)) //nolint:gosec // bounded by the tenant's people
	}
	return out, nil
}

// CancelMailing stops a mailing being sent.
func (h *Handler) CancelMailing(ctx context.Context, req oapi.CancelMailingRequestObject) (oapi.CancelMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.Cancel(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CancelMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.CancelMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CancelMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CancelMailing200JSONResponse(toAPIMailing(ml)), nil
}

// TestMailing sends a test to the caller.
func (h *Handler) TestMailing(ctx context.Context, req oapi.TestMailingRequestObject) (oapi.TestMailingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.SendTest(ctx, user, m, req.MailingId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.TestMailing403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.TestMailing404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.TestMailing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.TestMailing422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.TestMailing503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.TestMailing202Response{}, nil
}

// GetUnsubscribe says what an unsubscribe link is for.
func (h *Handler) GetUnsubscribe(ctx context.Context, req oapi.GetUnsubscribeRequestObject) (oapi.GetUnsubscribeResponseObject, error) {
	u, err := h.service.LookUpUnsubscribe(ctx, req.Params.Token)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.GetUnsubscribe404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.GetUnsubscribe200JSONResponse(toAPIUnsubscription(u)), nil
}

// Unsubscribe follows an unsubscribe link.
func (h *Handler) Unsubscribe(ctx context.Context, req oapi.UnsubscribeRequestObject) (oapi.UnsubscribeResponseObject, error) {
	u, err := h.service.Unsubscribe(ctx, req.Params.Token)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.Unsubscribe404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.Unsubscribe200JSONResponse(toAPIUnsubscription(u)), nil
}

func toAPISettings(s *Settings, clicks bool) oapi.MailSettings {
	if s == nil {
		return oapi.MailSettings{ClicksCounted: clicks}
	}
	updated := s.UpdatedAt.UTC()
	return oapi.MailSettings{
		Configured: true, FromName: &s.FromName, ReplyTo: &s.ReplyTo, PostalAddress: &s.PostalAddress, UpdatedAt: &updated,
		ClicksCounted: clicks,
	}
}

func fromAPIContent(c *oapi.MailingContent) *Content {
	if c == nil {
		return nil
	}
	return &Content{Subject: c.Subject, Body: c.Body}
}

func toAPIContent(c *Content) *oapi.MailingContent {
	if c == nil {
		return nil
	}
	return &oapi.MailingContent{Subject: c.Subject, Body: c.Body}
}

func toAPIMailing(ml Mailing) oapi.Mailing {
	out := oapi.Mailing{
		Id: ml.ID, Name: ml.Name, Status: oapi.MailingStatus(ml.Status), En: toAPIContent(ml.EN), Fr: toAPIContent(ml.FR),
		RequireOptIn: ml.RequireOptIn, CreatedBy: ml.CreatedBy, StartedAt: utc(ml.StartedAt), FinishedAt: utc(ml.FinishedAt),
		CreatedAt: ml.CreatedAt.UTC(), UpdatedAt: ml.UpdatedAt.UTC(),
	}
	if ml.ListID != uuid.Nil {
		id := openapi_types.UUID(ml.ListID)
		out.ListId = &id
	}
	if ml.SentBy != uuid.Nil {
		id := openapi_types.UUID(ml.SentBy)
		out.SentBy = &id
	}
	if pic := ml.Picture; pic != nil {
		out.Picture = &oapi.MailingPicture{Id: pic.ID, Width: pic.Width, Height: pic.Height}
		out.Picture.Alt.En, out.Picture.Alt.Fr = ml.PictureAlt["en"], ml.PictureAlt["fr"]
	}
	out.ScheduledAt = utc(ml.ScheduledAt)
	if ml.ScheduledBy != uuid.Nil {
		id := openapi_types.UUID(ml.ScheduledBy)
		out.ScheduledBy = &id
	}
	if ml.ScheduleFailure != "" {
		f := oapi.MailingScheduleFailure(ml.ScheduleFailure)
		out.ScheduleFailure = &f
	}
	out.ReviewRequestedAt, out.HeldUntil = utc(ml.ReviewRequestedAt), utc(ml.HeldUntil)
	if ml.ReviewRefusal != "" {
		out.ReviewRefusal = &ml.ReviewRefusal
	}
	if ml.RecipientCount != nil {
		n := int32(*ml.RecipientCount) //nolint:gosec // bounded by the tenant's people
		out.RecipientCount = &n
	}
	if st := ml.Stats; st != nil {
		out.Stats = ptr(toAPIStats(st))
	}
	if t := ml.Test; t != nil {
		out.AbTest = &oapi.MailingSubjectTest{
			SubjectEn: t.SubjectEN, SubjectFr: t.SubjectFR,
			Share: oapi.MailingSubjectTestShare(t.Share), WaitHours: int32(t.WaitHours), //nolint:gosec // 10 to 25, 1 to 24
		}
	}
	out.TestEndsAt = utc(ml.TestEndsAt)
	if v := ml.VariantStats; v != nil && v[VariantA] != nil && v[VariantB] != nil {
		out.StatsByVariant = &oapi.MailingVariantStats{A: toAPIStats(v[VariantA]), B: toAPIStats(v[VariantB])}
	}
	if w := ml.Winner; w != nil {
		out.Winner = &oapi.MailingWinner{
			Variant: oapi.MailingVariant(w.Variant), How: oapi.MailingWinnerHow(w.How), ChosenAt: w.ChosenAt.UTC(),
		}
		if w.ChosenBy != uuid.Nil {
			id := openapi_types.UUID(w.ChosenBy)
			out.Winner.ChosenBy = &id
		}
	}
	return out
}

func toAPIStats(st *Stats) oapi.MailingStats {
	n := func(v int) int32 { return int32(v) } //nolint:gosec // counts of recipients
	return oapi.MailingStats{
		Waiting: n(st.Waiting), Sent: n(st.Sent), Failed: n(st.Failed), Cancelled: n(st.Cancelled),
		Delivered: n(st.Delivered), Bounced: n(st.Bounced), Complained: n(st.Complained),
		Opened: n(st.Opened), Clicked: n(st.Clicked), Unsubscribed: n(st.Unsubscribed),
	}
}

func fromAPITest(t *oapi.MailingSubjectTest) *SubjectTest {
	if t == nil {
		return nil
	}
	return &SubjectTest{SubjectEN: t.SubjectEn, SubjectFR: t.SubjectFr, Share: int(t.Share), WaitHours: int(t.WaitHours)}
}

// ChooseMailingWinner ends a mailing's subject test with the subject an
// owner or admin chose.
func (h *Handler) ChooseMailingWinner(ctx context.Context, req oapi.ChooseMailingWinnerRequestObject) (oapi.ChooseMailingWinnerResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingSend) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.ChooseMailingWinner403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.ChooseMailingWinner400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	ml, err := h.service.ChooseWinner(ctx, user, m, req.MailingId, string(req.Body.Variant))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ChooseMailingWinner403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ChooseMailingWinner404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ChooseMailingWinner409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			// The spec's enum allows only a and b, so this is a malformed body.
			return oapi.ChooseMailingWinner400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "variant"))}, nil
		default:
			return nil, err
		}
	}
	return oapi.ChooseMailingWinner200JSONResponse(toAPIMailing(ml)), nil
}

func toAPIUnsubscription(u Unsubscription) oapi.Unsubscription {
	lang := oapi.UnsubscriptionLanguage(u.Language)
	if !slices.Contains([]oapi.UnsubscriptionLanguage{oapi.UnsubscriptionLanguageEn, oapi.UnsubscriptionLanguageFr, oapi.UnsubscriptionLanguageBoth}, lang) {
		lang = oapi.UnsubscriptionLanguageBoth
	}
	return oapi.Unsubscription{FromName: u.FromName, Language: lang, Unsubscribed: u.Unsubscribed}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

// ListPersonMailings lists the mailings a person was sent (decision 0042).
func (h *Handler) ListPersonMailings(ctx context.Context, req oapi.ListPersonMailingsRequestObject) (oapi.ListPersonMailingsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor := ""
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListPersonMailings400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
		}
	}
	page, next, err := h.service.SentTo(ctx, user, m, uuid.UUID(req.PersonId), cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListPersonMailings400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListPersonMailings403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ReceivedMailingPage{Data: make([]oapi.ReceivedMailing, len(page))}
	for i, r := range page {
		out.Data[i] = oapi.ReceivedMailing{
			Id: r.ID, MailingId: r.MailingID, Name: r.Name, SubjectEn: r.SubjectEN, SubjectFr: r.SubjectFR,
			Email: r.Email, Language: oapi.ReceivedMailingLanguage(r.Language), Status: oapi.ReceivedMailingStatus(r.Status),
			SentAt: utcPtr(r.SentAt), DeliveredAt: utcPtr(r.DeliveredAt), BouncedAt: utcPtr(r.BouncedAt),
			ComplainedAt: utcPtr(r.ComplainedAt), OpenedAt: utcPtr(r.OpenedAt), ClickedAt: utcPtr(r.ClickedAt),
			UnsubscribedAt: utcPtr(r.UnsubscribedAt),
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListPersonMailings200JSONResponse(out), nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
