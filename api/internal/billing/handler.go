package billing

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the billing operations of oapi.StrictServerInterface:
// the workspace's, and Helcim's webhook, which no one signs in for.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("billing: handler reached without an authenticated user")
	errNoMembership = errors.New("billing: handler reached without a resolved tenant")
	errNoRawBody    = errors.New("billing: webhook reached without its raw body")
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

// problem turns an error from the service into a status and body; 0 for
// an unexpected error, returned as it is.
func problem(ctx context.Context, err error) (int, oapi.Error) {
	var invalidErr *InvalidError
	switch {
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.As(err, &invalidErr):
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(invalidErr.Field, apierror.DetailInvalid, invalidErr.Message))
	case errors.Is(err, ErrOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Billing is not set up on this server.")
	case errors.Is(err, ErrProviderUnavailable):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ServiceUnavailable, "Helcim did not answer. Try again in a few minutes.")
	case errors.Is(err, ErrCheckoutNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrCheckoutFailed):
		return http.StatusConflict, apierror.New(ctx, apierror.CheckoutFailed, "The card check did not go through. Start again.")
	case errors.Is(err, ErrAlreadySubscribed):
		return http.StatusConflict, apierror.New(ctx, apierror.AlreadySubscribed, "The workspace is already subscribed.")
	case errors.Is(err, ErrNotNeeded):
		return http.StatusConflict, apierror.New(ctx, apierror.BillingNotNeeded, "The workspace does not pay for Writ.")
	case errors.Is(err, ErrNoCustomer):
		return http.StatusConflict, apierror.New(ctx, apierror.NoBillingCustomer, "The workspace has not subscribed yet.")
	case errors.Is(err, ErrNotSubscribed):
		return http.StatusConflict, apierror.New(ctx, apierror.NotSubscribed, "The workspace has no subscription to change.")
	case errors.Is(err, ErrWebhookOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Helcim's webhook is not set up on this server.")
	case errors.Is(err, ErrBadSignature):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The request is not from Helcim.")
	case errors.Is(err, ErrBadWebhook):
		return http.StatusBadRequest, apierror.New(ctx, apierror.BadRequest, "The body is not a notice from Helcim.")
	}
	return 0, oapi.Error{}
}

func toAPI(a Account) oapi.BillingAccount {
	plans := make([]oapi.BillingPlan, len(a.Plans))
	for i, p := range a.Plans {
		plans[i] = oapi.BillingPlan(p)
	}
	out := oapi.BillingAccount{Billing: tenants.ToAPIBilling(a.Billing, time.Now()), Plans: plans, CanSubscribe: a.CanSubscribe}
	if a.Card != nil {
		out.Card = &oapi.BillingCard{Brand: a.Card.Brand, Last4: a.Card.Last4}
	}
	if s := a.Subscription; s != nil {
		sub := oapi.BillingSubscription{Status: oapi.BillingSubscriptionStatus(s.Status), CancelAtPeriodEnd: s.CancelAtPeriodEnd}
		if s.Plan != nil {
			p := oapi.BillingPlan(*s.Plan)
			sub.Plan = &p
		}
		if s.CurrentPeriodEnd != nil {
			end := s.CurrentPeriodEnd.UTC()
			sub.CurrentPeriodEnd = &end
		}
		out.Subscription = &sub
	}
	return out
}

func toCheckout(c CheckoutStart) oapi.BillingCheckout {
	return oapi.BillingCheckout{CheckoutId: c.ID, CheckoutToken: c.Token, StandIn: c.StandIn, ExpiresAt: c.ExpiresAt.UTC()}
}

// GetBilling returns the workspace's billing.
func (h *Handler) GetBilling(ctx context.Context, _ oapi.GetBillingRequestObject) (oapi.GetBillingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.Get(ctx, user, m)
	if err != nil {
		if status, b := problem(ctx, err); status == http.StatusForbidden {
			return oapi.GetBilling403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		}
		return nil, err
	}
	return oapi.GetBilling200JSONResponse(toAPI(a)), nil
}

// StartBillingCheckout starts a card check that subscribes the workspace.
func (h *Handler) StartBillingCheckout(ctx context.Context, req oapi.StartBillingCheckoutRequestObject) (oapi.StartBillingCheckoutResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.service.Checkout(ctx, user, m, Plan(req.Body.Plan), string(req.Body.Locale))
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.StartBillingCheckout403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.StartBillingCheckout409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.StartBillingCheckout422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.StartBillingCheckout503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.StartBillingCheckout200JSONResponse(toCheckout(c)), nil
}

// StartBillingCardChange starts a card check that changes the card.
func (h *Handler) StartBillingCardChange(ctx context.Context, req oapi.StartBillingCardChangeRequestObject) (oapi.StartBillingCardChangeResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.service.ChangeCard(ctx, user, m, string(req.Body.Locale))
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.StartBillingCardChange403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.StartBillingCardChange409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			// The contract's Locale enum refuses anything else first.
			return oapi.StartBillingCardChange400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.StartBillingCardChange503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.StartBillingCardChange200JSONResponse(toCheckout(c)), nil
}

// FinishBillingCheckout finishes a card check.
func (h *Handler) FinishBillingCheckout(ctx context.Context, req oapi.FinishBillingCheckoutRequestObject) (oapi.FinishBillingCheckoutResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.Finish(ctx, user, m, req.CheckoutId, req.Body.TransactionId)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.FinishBillingCheckout403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusNotFound:
			return oapi.FinishBillingCheckout404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.FinishBillingCheckout409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.FinishBillingCheckout422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.FinishBillingCheckout503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.FinishBillingCheckout200JSONResponse(toAPI(a)), nil
}

// SwitchBillingPlan switches the plan from the next billing date.
func (h *Handler) SwitchBillingPlan(ctx context.Context, req oapi.SwitchBillingPlanRequestObject) (oapi.SwitchBillingPlanResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.SwitchPlan(ctx, user, m, Plan(req.Body.Plan))
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SwitchBillingPlan403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.SwitchBillingPlan409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SwitchBillingPlan422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SwitchBillingPlan503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SwitchBillingPlan200JSONResponse(toAPI(a)), nil
}

// CancelBilling cancels the subscription.
func (h *Handler) CancelBilling(ctx context.Context, _ oapi.CancelBillingRequestObject) (oapi.CancelBillingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.Cancel(ctx, user, m)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CancelBilling403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.CancelBilling409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.CancelBilling503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CancelBilling200JSONResponse(toAPI(a)), nil
}

func header(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// ReceiveHelcimBillingWebhook takes a notice from Helcim. The body was
// kept as it arrived by httpserver.CaptureWebhookBody (RawBody).
func (h *Handler) ReceiveHelcimBillingWebhook(ctx context.Context, req oapi.ReceiveHelcimBillingWebhookRequestObject) (oapi.ReceiveHelcimBillingWebhookResponseObject, error) {
	body, ok := RawBody(ctx)
	if !ok {
		return nil, errNoRawBody
	}
	p := req.Params
	if err := h.service.Receive(ctx, body, header(p.WebhookId), header(p.WebhookTimestamp), header(p.WebhookSignature)); err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ReceiveHelcimBillingWebhook400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		case http.StatusForbidden:
			return oapi.ReceiveHelcimBillingWebhook403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReceiveHelcimBillingWebhook503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReceiveHelcimBillingWebhook200Response{}, nil
}
