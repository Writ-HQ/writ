package webhooks

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the webhook operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("webhooks: handler reached without an authenticated user")
	errNoMembership = errors.New("webhooks: handler reached without a resolved tenant")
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

// page reads a list's cursor and limit; ok is false for a bad limit.
func page(cursor *string, limit *int32) (string, int, bool) {
	c, l := "", 0
	if cursor != nil {
		c = *cursor
	}
	if limit != nil {
		l = int(*limit)
		if l < 1 || l > MaxPageSize {
			return "", 0, false
		}
	}
	return c, l, true
}

func badLimit(ctx context.Context) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest,
		"The request is malformed.", apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func badCursor(ctx context.Context) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action."))
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func notConfigured(ctx context.Context) oapi.ServiceUnavailableJSONResponse {
	return oapi.ServiceUnavailableJSONResponse(apierror.New(ctx, apierror.ProviderNotConfigured, "Webhooks are not set up on this server."))
}

func invalid(ctx context.Context, inv *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if inv.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(inv.Field, code, inv.Message)))
}

func fromAPIEvents(in []oapi.WebhookEventType) []events.Type {
	out := make([]events.Type, len(in))
	for i, t := range in {
		out[i] = events.Type(t)
	}
	return out
}

// ListWebhooks lists the tenant's endpoints.
func (h *Handler) ListWebhooks(ctx context.Context, req oapi.ListWebhooksRequestObject) (oapi.ListWebhooksResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := page(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListWebhooks400JSONResponse{BadRequestJSONResponse: badLimit(ctx)}, nil
	}
	list, next, err := h.service.List(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListWebhooks400JSONResponse{BadRequestJSONResponse: badCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListWebhooks403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.WebhookPage{Data: make([]oapi.Webhook, len(list))}
	for i, e := range list {
		out.Data[i] = ToAPI(e)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListWebhooks200JSONResponse(out), nil
}

// CreateWebhook adds an endpoint.
func (h *Handler) CreateWebhook(ctx context.Context, req oapi.CreateWebhookRequestObject) (oapi.CreateWebhookResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in New
	if b := req.Body; b != nil {
		in = New{URL: b.Url, Events: fromAPIEvents(b.Events)}
		if b.Description != nil {
			in.Description = *b.Description
		}
		if b.IncludePersonalData != nil {
			in.IncludePersonalData = *b.IncludePersonalData
		}
	}
	created, err := h.service.Create(ctx, user, m, in)
	var inv *InvalidError
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.CreateWebhook403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.CreateWebhook503JSONResponse{ServiceUnavailableJSONResponse: notConfigured(ctx)}, nil
	case errors.As(err, &inv):
		return oapi.CreateWebhook422JSONResponse{ValidationFailedJSONResponse: invalid(ctx, inv)}, nil
	case errors.Is(err, ErrTooMany):
		return oapi.CreateWebhook409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.TooManyWebhooks,
			"The workspace has as many webhook endpoints as it may. Remove one first."))}, nil
	case err != nil:
		return nil, err
	}
	w := ToAPI(created.Endpoint)
	return oapi.CreateWebhook201JSONResponse{
		Id: w.Id, Url: w.Url, Description: w.Description, Events: w.Events, IncludePersonalData: w.IncludePersonalData,
		Status: oapi.CreatedWebhookStatus(w.Status), CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		Secret: created.Secret,
	}, nil
}

// GetWebhook returns an endpoint.
func (h *Handler) GetWebhook(ctx context.Context, req oapi.GetWebhookRequestObject) (oapi.GetWebhookResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.service.Get(ctx, user, m, uuid.UUID(req.WebhookId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetWebhook403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetWebhook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetWebhook200JSONResponse(ToAPI(e)), nil
}

// UpdateWebhook changes an endpoint.
func (h *Handler) UpdateWebhook(ctx context.Context, req oapi.UpdateWebhookRequestObject) (oapi.UpdateWebhookResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var c Change
	if b := req.Body; b != nil {
		c = Change{URL: b.Url, Description: b.Description, IncludePersonalData: b.IncludePersonalData, Paused: b.Paused}
		if b.Events != nil {
			c.Events = fromAPIEvents(*b.Events)
			if c.Events == nil {
				c.Events = []events.Type{}
			}
		}
	}
	e, err := h.service.Update(ctx, user, m, uuid.UUID(req.WebhookId), c)
	var inv *InvalidError
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateWebhook403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.As(err, &inv):
		return oapi.UpdateWebhook422JSONResponse{ValidationFailedJSONResponse: invalid(ctx, inv)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateWebhook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateWebhook200JSONResponse(ToAPI(e)), nil
}

// DeleteWebhook removes an endpoint.
func (h *Handler) DeleteWebhook(ctx context.Context, req oapi.DeleteWebhookRequestObject) (oapi.DeleteWebhookResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.Delete(ctx, user, m, uuid.UUID(req.WebhookId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteWebhook403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteWebhook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteWebhook204Response{}, nil
}

// RotateWebhookSecret gives an endpoint a new secret.
func (h *Handler) RotateWebhookSecret(ctx context.Context, req oapi.RotateWebhookSecretRequestObject) (oapi.RotateWebhookSecretResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	secret, err := h.service.RotateSecret(ctx, user, m, uuid.UUID(req.WebhookId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RotateWebhookSecret403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.RotateWebhookSecret503JSONResponse{ServiceUnavailableJSONResponse: notConfigured(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RotateWebhookSecret404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RotateWebhookSecret200JSONResponse{Secret: secret}, nil
}

// TestWebhook queues a test delivery.
func (h *Handler) TestWebhook(ctx context.Context, req oapi.TestWebhookRequestObject) (oapi.TestWebhookResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.service.Test(ctx, user, m, uuid.UUID(req.WebhookId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.TestWebhook403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.TestWebhook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.TestWebhook202JSONResponse(toAPIDelivery(d)), nil
}

// ListWebhookDeliveries lists an endpoint's recent deliveries.
func (h *Handler) ListWebhookDeliveries(ctx context.Context, req oapi.ListWebhookDeliveriesRequestObject) (oapi.ListWebhookDeliveriesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := page(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListWebhookDeliveries400JSONResponse{BadRequestJSONResponse: badLimit(ctx)}, nil
	}
	list, next, err := h.service.Deliveries(ctx, user, m, uuid.UUID(req.WebhookId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListWebhookDeliveries400JSONResponse{BadRequestJSONResponse: badCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListWebhookDeliveries403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListWebhookDeliveries404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.WebhookDeliveryPage{Data: make([]oapi.WebhookDelivery, len(list))}
	for i, d := range list {
		out.Data[i] = toAPIDelivery(d)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListWebhookDeliveries200JSONResponse(out), nil
}

// ToAPI is an endpoint as the API returns it.
func ToAPI(e Endpoint) oapi.Webhook {
	out := oapi.Webhook{
		Id: openapi_types.UUID(e.ID), Url: e.URL, Description: e.Description, Events: make([]oapi.WebhookEventType, len(e.Events)),
		IncludePersonalData: e.IncludePersonalData, Status: oapi.WebhookStatusActive, CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
	for i, t := range e.Events {
		out.Events[i] = oapi.WebhookEventType(t)
	}
	if e.Paused {
		out.Status = oapi.WebhookStatusPaused
	}
	if e.CreatedBy != nil {
		out.CreatedBy = &oapi.Teammate{Id: openapi_types.UUID(e.CreatedBy.ID), DisplayName: e.CreatedBy.DisplayName}
	}
	return out
}

func toAPIDelivery(d Delivery) oapi.WebhookDelivery {
	out := oapi.WebhookDelivery{
		Id: openapi_types.UUID(d.ID), EventType: d.EventType, Status: oapi.WebhookDeliveryStatus(d.Status), Attempts: d.Attempts,
		ResponseStatus: d.ResponseStatus, CreatedAt: d.CreatedAt.UTC(), LastAttemptAt: utc(d.LastAttemptAt), DeliveredAt: utc(d.DeliveredAt),
	}
	if d.Error != nil {
		e := oapi.WebhookDeliveryError(*d.Error)
		out.Error = &e
	}
	return out
}

func utc[T interface{ UTC() T }](t *T) *T {
	if t == nil {
		return nil
	}
	u := (*t).UTC()
	return &u
}
