package billing

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the billing operations of oapi.StrictServerInterface:
// the workspace's, and Stripe's billing webhook, which no one signs in for.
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
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ServiceUnavailable, "Stripe did not answer. Try again in a few minutes.")
	case errors.Is(err, ErrAlreadySubscribed):
		return http.StatusConflict, apierror.New(ctx, apierror.AlreadySubscribed, "The workspace is already subscribed; change it in Stripe's portal.")
	case errors.Is(err, ErrNotNeeded):
		return http.StatusConflict, apierror.New(ctx, apierror.BillingNotNeeded, "The workspace does not pay for Writ.")
	case errors.Is(err, ErrNoCustomer):
		return http.StatusConflict, apierror.New(ctx, apierror.NoBillingCustomer, "The workspace has not subscribed yet.")
	case errors.Is(err, ErrWebhookOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Stripe's billing webhook is not set up on this server.")
	case errors.Is(err, ErrBadSignature):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The request is not from Stripe.")
	case errors.Is(err, ErrBadWebhook):
		return http.StatusBadRequest, apierror.New(ctx, apierror.BadRequest, "The body is not an event from Stripe.")
	}
	return 0, oapi.Error{}
}

func toAPI(a Account) oapi.BillingAccount {
	plans := make([]oapi.BillingPlan, len(a.Plans))
	for i, p := range a.Plans {
		plans[i] = oapi.BillingPlan(p)
	}
	out := oapi.BillingAccount{Billing: tenants.ToAPIBilling(a.Billing, time.Now()), Plans: plans, Customer: a.Customer, CanSubscribe: a.CanSubscribe}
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

// StartBillingCheckout returns a link to Stripe Checkout.
func (h *Handler) StartBillingCheckout(ctx context.Context, req oapi.StartBillingCheckoutRequestObject) (oapi.StartBillingCheckoutResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	link, err := h.service.Checkout(ctx, user, m, Plan(req.Body.Plan), string(req.Body.Locale))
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
	return oapi.StartBillingCheckout200JSONResponse{Url: link}, nil
}

// OpenBillingPortal returns a link to Stripe's customer portal.
func (h *Handler) OpenBillingPortal(ctx context.Context, req oapi.OpenBillingPortalRequestObject) (oapi.OpenBillingPortalResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	link, err := h.service.Portal(ctx, user, m, string(req.Body.Locale))
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.OpenBillingPortal403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.OpenBillingPortal409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			// The contract's Locale enum refuses anything else first.
			return oapi.OpenBillingPortal400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.OpenBillingPortal503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.OpenBillingPortal200JSONResponse{Url: link}, nil
}

// ReceiveStripeBillingWebhook keeps an event from Stripe. The body was
// kept as it arrived by httpserver.CaptureWebhookBody (stripehook.RawBody,
// which holds Stripe's bodies for both endpoints).
func (h *Handler) ReceiveStripeBillingWebhook(ctx context.Context, req oapi.ReceiveStripeBillingWebhookRequestObject) (oapi.ReceiveStripeBillingWebhookResponseObject, error) {
	body, ok := stripehook.RawBody(ctx)
	if !ok {
		return nil, errNoRawBody
	}
	signature := ""
	if req.Params.StripeSignature != nil {
		signature = *req.Params.StripeSignature
	}
	if err := h.service.Receive(ctx, body, signature); err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ReceiveStripeBillingWebhook400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		case http.StatusForbidden:
			return oapi.ReceiveStripeBillingWebhook403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReceiveStripeBillingWebhook503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReceiveStripeBillingWebhook200Response{}, nil
}
