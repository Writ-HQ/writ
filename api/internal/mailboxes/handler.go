package mailboxes

import (
	"context"
	"errors"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the mailbox operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("mailboxes: handler reached without an authenticated user")
	errNoMembership = errors.New("mailboxes: handler reached without a resolved tenant")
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

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action."))
}

// stepCodes are the error codes of a failed connection test. A recipient
// refused is the mailbox's own address, so it is the sender refused.
var stepCodes = map[Step]apierror.Code{
	StepConnection: apierror.ConnectionFailed,
	StepTLS:        apierror.TLSRequired,
	StepSignIn:     apierror.SignInRefused,
	StepSender:     apierror.SenderRefused,
	StepRecipient:  apierror.SenderRefused,
	StepTimeout:    apierror.Timeout,
	StepAddress:    apierror.AddressNotAllowed,
}

// GetMailbox returns the caller's mailbox, if any.
func (h *Handler) GetMailbox(ctx context.Context, _ oapi.GetMailboxRequestObject) (oapi.GetMailboxResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	mb, err := h.service.Get(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetMailbox403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.GetMailbox200JSONResponse{Available: h.service.Available()}
	if mb != nil {
		api := ToAPI(*mb)
		out.Mailbox = &api
	}
	return out, nil
}

// ConnectMailbox tests and saves the caller's mailbox.
func (h *Handler) ConnectMailbox(ctx context.Context, req oapi.ConnectMailboxRequestObject) (oapi.ConnectMailboxResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	mb, err := h.service.Connect(ctx, user, m, Connect{
		Address: b.Address, DisplayName: b.DisplayName, Host: b.Host, Port: int(b.Port), Username: b.Username, Password: b.Password,
	})
	var (
		inv *InvalidError
		se  *SendError
	)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ConnectMailbox403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.ConnectMailbox503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(
			apierror.New(ctx, apierror.ProviderNotConfigured, "Own mailboxes are not set up on this server."))}, nil
	case errors.As(err, &inv):
		code := apierror.DetailInvalid
		if inv.Required {
			code = apierror.DetailRequired
		}
		return oapi.ConnectMailbox422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.", apierror.Detail(inv.Field, code, inv.Message)))}, nil
	case errors.As(err, &se):
		return oapi.ConnectMailbox422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, stepCodes[se.Step], "The mailbox could not send a test email."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ConnectMailbox200JSONResponse(ToAPI(mb)), nil
}

// DisconnectMailbox forgets the caller's mailbox.
func (h *Handler) DisconnectMailbox(ctx context.Context, _ oapi.DisconnectMailboxRequestObject) (oapi.DisconnectMailboxResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	switch err := h.service.Disconnect(ctx, user, m); {
	case errors.Is(err, ErrForbidden):
		return oapi.DisconnectMailbox403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DisconnectMailbox204Response{}, nil
}

// ToAPI returns a mailbox as the API shows it.
func ToAPI(m Mailbox) oapi.OwnMailbox {
	status := oapi.Working
	if m.NeedsReconnectSince != nil {
		status = oapi.NeedsReconnect
	}
	return oapi.OwnMailbox{
		Id: m.ID, Address: openapi_types.Email(m.Address), DisplayName: m.DisplayName, Host: m.Host,
		Port: oapi.OwnMailboxPort(m.Port), Username: m.Username, Status: status, //nolint:gosec // 465 or 587
		NeedsReconnectSince: m.NeedsReconnectSince, VerifiedAt: m.VerifiedAt, LastUsedAt: m.LastUsedAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
