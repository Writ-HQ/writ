package payments

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the payments operations of oapi.StrictServerInterface:
// the workspace's, and the payment page's and Stripe's webhook, which no
// one signs in for.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("payments: handler reached without an authenticated user")
	errNoMembership = errors.New("payments: handler reached without a resolved tenant")
	errNoRawBody    = errors.New("payments: webhook reached without its raw body")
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
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.Is(err, ErrInvalidCursor):
		return http.StatusBadRequest, apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
	case errors.As(err, &invalidErr):
		code := apierror.DetailInvalid
		if invalidErr.Required {
			code = apierror.DetailRequired
		}
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(invalidErr.Field, code, invalidErr.Message))
	case errors.Is(err, ErrOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Payments are not set up on this server.")
	case errors.Is(err, ErrProviderUnavailable):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ServiceUnavailable, "Helcim did not answer. Try again in a few minutes.")
	case errors.Is(err, ErrNotReady):
		return http.StatusConflict, apierror.New(ctx, apierror.PaymentAccountRequired, "Connect a Helcim account first.")
	case errors.Is(err, ErrClosed):
		return http.StatusConflict, apierror.New(ctx, apierror.PaymentClosed, "This payment link cannot be paid.")
	case errors.Is(err, ErrCheckoutFailed):
		return http.StatusConflict, apierror.New(ctx, apierror.CheckoutFailed, "The payment did not go through. Start again.")
	case errors.Is(err, ErrNotStoppable):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, "There are no monthly payments to stop.")
	case errors.Is(err, ErrWebhookOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Stripe's webhook is not set up on this server.")
	case errors.Is(err, ErrBadSignature):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The request is not from Stripe.")
	case errors.Is(err, ErrBadWebhook):
		return http.StatusBadRequest, apierror.New(ctx, apierror.BadRequest, "The body is not an event from Stripe.")
	}
	return 0, oapi.Error{}
}

func toAPIAccount(a Account) oapi.PaymentAccount {
	out := oapi.PaymentAccount{Status: oapi.PaymentAccountStatus(a.Status), TokenHint: a.TokenHint}
	if a.ConnectedAt != nil {
		at := a.ConnectedAt.UTC()
		out.ConnectedAt = &at
	}
	if a.ConnectedBy != nil {
		by := *a.ConnectedBy
		out.ConnectedBy = &by
	}
	return out
}

// ToAPI is a payment as the API gives it, for other modules that make
// payments (decision 0062).
func ToAPI(p Payment) oapi.Payment { return toAPIPayment(p) }

// Problem is the status and body the API answers a payments error with,
// for other modules that make payments.
func Problem(ctx context.Context, err error) (int, oapi.Error) { return problem(ctx, err) }

func toAPIPayment(p Payment) oapi.Payment {
	out := oapi.Payment{
		Id: p.ID, Kind: oapi.PaymentKind(p.Kind), AmountCents: p.AmountCents, Currency: oapi.PaymentCurrency(p.Currency),
		Description: p.Description, Status: oapi.PaymentStatus(p.Status), RefundedCents: p.RefundedCents,
		PersonId: p.PersonID, PayerName: p.PayerName, PayerEmail: p.PayerEmail, CheckoutUrl: p.CheckoutURL,
		SubscriptionStoppable: p.Stoppable, RequestedBy: p.RequestedBy, CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.ExpiresAt != nil && p.Status == Open {
		at := p.ExpiresAt.UTC()
		out.ExpiresAt = &at
	}
	if p.PaidAt != nil {
		at := p.PaidAt.UTC()
		out.PaidAt = &at
	}
	if p.SubscriptionStatus != nil {
		s := oapi.SubscriptionStatus(*p.SubscriptionStatus)
		out.SubscriptionStatus = &s
	}
	if p.Purpose != nil && p.Purpose.Kind == PurposeMembership {
		id := p.Purpose.ID
		out.MembershipId = &id
	}
	return out
}

// GetPaymentAccount returns the workspace's Helcim account.
func (h *Handler) GetPaymentAccount(ctx context.Context, _ oapi.GetPaymentAccountRequestObject) (oapi.GetPaymentAccountResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.GetAccount(ctx, user, m)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetPaymentAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetPaymentAccount200JSONResponse(toAPIAccount(a)), nil
}

// DisconnectPaymentAccount stops taking payments through the account.
func (h *Handler) DisconnectPaymentAccount(ctx context.Context, _ oapi.DisconnectPaymentAccountRequestObject) (oapi.DisconnectPaymentAccountResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.Disconnect(ctx, user, m); err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DisconnectPaymentAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusNotFound:
			return oapi.DisconnectPaymentAccount404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DisconnectPaymentAccount204Response{}, nil
}

// ConnectPaymentAccount keeps the workspace's Helcim API token.
func (h *Handler) ConnectPaymentAccount(ctx context.Context, req oapi.ConnectPaymentAccountRequestObject) (oapi.ConnectPaymentAccountResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ConnectPaymentAccount400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is required."))}, nil
	}
	a, err := h.service.ConnectAccount(ctx, user, m, req.Body.Token)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ConnectPaymentAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ConnectPaymentAccount422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ConnectPaymentAccount503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ConnectPaymentAccount200JSONResponse(toAPIAccount(a)), nil
}

// ListPayments lists payments.
func (h *Handler) ListPayments(ctx context.Context, req oapi.ListPaymentsRequestObject) (oapi.ListPaymentsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit := "", 0
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListPayments400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
					apierror.Detail("limit", apierror.DetailInvalid, "The parameter is missing or invalid.")))}, nil
		}
	}
	var person *uuid.UUID
	if req.Params.PersonId != nil {
		id := *req.Params.PersonId
		person = &id
	}
	page, next, err := h.service.ListPayments(ctx, user, m, person, cursor, limit)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListPayments403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusBadRequest:
			return oapi.ListPayments400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ListPayments200JSONResponse{Data: make([]oapi.Payment, len(page))}
	for i, p := range page {
		out.Data[i] = toAPIPayment(p)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return out, nil
}

// CreatePayment makes a payment link.
func (h *Handler) CreatePayment(ctx context.Context, req oapi.CreatePaymentRequestObject) (oapi.CreatePaymentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.CreatePayment400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is required."))}, nil
	}
	in := PaymentInput{AmountCents: req.Body.AmountCents, Kind: Kind(req.Body.Kind), Description: req.Body.Description}
	if req.Body.PersonId != nil {
		id := *req.Body.PersonId
		in.PersonID = &id
	}
	if req.Body.Language != nil {
		in.Language = string(*req.Body.Language)
	}
	p, err := h.service.CreatePayment(ctx, user, m, in)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreatePayment403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreatePayment422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.CreatePayment409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.CreatePayment503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreatePayment201JSONResponse(toAPIPayment(p)), nil
}

// GetPayment returns one payment.
func (h *Handler) GetPayment(ctx context.Context, req oapi.GetPaymentRequestObject) (oapi.GetPaymentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.GetPayment(ctx, user, m, req.PaymentId)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetPayment403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusNotFound:
			return oapi.GetPayment404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetPayment200JSONResponse(toAPIPayment(p)), nil
}

// StopMonthlyPayments stops the monthly payments a payment belongs to.
func (h *Handler) StopMonthlyPayments(ctx context.Context, req oapi.StopMonthlyPaymentsRequestObject) (oapi.StopMonthlyPaymentsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.StopMonthly(ctx, user, m, req.PaymentId)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.StopMonthlyPayments403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusNotFound:
			return oapi.StopMonthlyPayments404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.StopMonthlyPayments409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.StopMonthlyPayments200JSONResponse(toAPIPayment(p)), nil
}

// ReceiveStripeWebhook keeps an event from Stripe.
func (h *Handler) ReceiveStripeWebhook(ctx context.Context, req oapi.ReceiveStripeWebhookRequestObject) (oapi.ReceiveStripeWebhookResponseObject, error) {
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
			return oapi.ReceiveStripeWebhook400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(b)}, nil
		case http.StatusForbidden:
			return oapi.ReceiveStripeWebhook403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReceiveStripeWebhook503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReceiveStripeWebhook200Response{}, nil
}

func toAPILink(l Link) oapi.PaymentLink {
	return oapi.PaymentLink{
		WorkspaceName: l.WorkspaceName, Description: l.Description, AmountCents: l.AmountCents,
		Currency: oapi.PaymentLinkCurrency(l.Currency), Kind: oapi.PaymentKind(l.Kind), Status: oapi.PaymentLinkStatus(l.Status),
		AsksPayer: l.AsksPayer, Language: oapi.Locale(l.Language),
	}
}

// PreviewPaymentLink returns what a payment link is for.
func (h *Handler) PreviewPaymentLink(ctx context.Context, req oapi.PreviewPaymentLinkRequestObject) (oapi.PreviewPaymentLinkResponseObject, error) {
	if req.Body == nil {
		return oapi.PreviewPaymentLink400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is required."))}, nil
	}
	l, err := h.service.PreviewLink(ctx, req.Body.Token)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.PreviewPaymentLink404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.PreviewPaymentLink200JSONResponse(toAPILink(l)), nil
}

// StartPaymentCheckout starts an attempt to pay a link.
func (h *Handler) StartPaymentCheckout(ctx context.Context, req oapi.StartPaymentCheckoutRequestObject) (oapi.StartPaymentCheckoutResponseObject, error) {
	if req.Body == nil {
		return oapi.StartPaymentCheckout400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is required."))}, nil
	}
	var payer Payer
	if req.Body.PayerName != nil {
		payer.Name = *req.Body.PayerName
	}
	if req.Body.PayerEmail != nil {
		payer.Email = *req.Body.PayerEmail
	}
	a, err := h.service.StartCheckout(ctx, req.Body.Token, payer)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.StartPaymentCheckout404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.StartPaymentCheckout409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.StartPaymentCheckout422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.StartPaymentCheckout503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.StartPaymentCheckout200JSONResponse{
		CheckoutId: a.ID, CheckoutToken: a.CheckoutToken, StandIn: a.StandIn, ExpiresAt: a.ExpiresAt.UTC(),
	}, nil
}

// FinishPaymentCheckout records the payment of an attempt.
func (h *Handler) FinishPaymentCheckout(ctx context.Context, req oapi.FinishPaymentCheckoutRequestObject) (oapi.FinishPaymentCheckoutResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishPaymentCheckout400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is required."))}, nil
	}
	l, err := h.service.FinishCheckout(ctx, req.Body.Token, req.Body.CheckoutId, req.Body.TransactionId)
	if err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.FinishPaymentCheckout404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(b)}, nil
		case http.StatusConflict:
			return oapi.FinishPaymentCheckout409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.FinishPaymentCheckout503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.FinishPaymentCheckout200JSONResponse(toAPILink(l)), nil
}
