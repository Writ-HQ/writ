package signin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"math"
	"net"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Handler serves the sign-in operations. With no Service, or no Handler
// at all (this server does not run Writ's own sign-in), every operation
// is 503 provider_not_configured.
type Handler struct {
	service *Service
	key     [32]byte
	// recorder records changes to sign-in methods (account_handler.go).
	recorder Recorder
}

// NewHandler returns the handler; clientKey is SIGNIN_CLIENT_KEY.
func NewHandler(service *Service, clientKey string) *Handler {
	return &Handler{service: service, key: sha256.Sum256([]byte(clientKey))}
}

// response is what each operation answers, before it is put in the
// operation's own generated types.
type response struct {
	status     int
	step       oapi.SignInStep
	body       oapi.Error
	retryAfter *int32
	// err is an unexpected error, for the server to log and report as a
	// 500.
	err error
}

// run checks the caller and the configuration, then calls f with the
// visitor's address.
func (h *Handler) run(ctx context.Context, key string, address *string, f func(address string) (Step, error)) response {
	if r, ok := h.guard(ctx, key); !ok {
		return r
	}
	step, err := f(visitor(address))
	if err != nil {
		return failure(ctx, err)
	}
	return response{status: http.StatusOK, step: toAPI(step)}
}

// guard refuses a server without Writ's own sign-in (503) and a caller
// without the web app's key (404, as for a path that does not exist).
func (h *Handler) guard(ctx context.Context, key string) (response, bool) {
	if h == nil || h.service == nil {
		return response{status: http.StatusServiceUnavailable, body: apierror.New(ctx, apierror.ProviderNotConfigured, "This server does not run Writ's own sign-in.")}, false
	}
	given := sha256.Sum256([]byte(key))
	if subtle.ConstantTimeCompare(given[:], h.key[:]) != 1 {
		return response{status: http.StatusNotFound, body: apierror.New(ctx, apierror.NotFound, "Not found.")}, false
	}
	return response{}, true
}

// failure is the response for the service's error.
func failure(ctx context.Context, err error) response {
	var limited *LimitedError
	switch {
	case errors.As(err, &limited):
		seconds := int32(max(1, math.Ceil(limited.RetryAfter.Seconds())))
		return response{status: http.StatusTooManyRequests, retryAfter: &seconds,
			body: apierror.New(ctx, apierror.RateLimited, "Too many tries. Try again later.")}
	case errors.Is(err, ErrFailed):
		return response{status: http.StatusBadRequest, body: apierror.New(ctx, apierror.SignInFailed, "The email address or the password is not right.")}
	case errors.Is(err, ErrCode):
		return response{status: http.StatusBadRequest, body: apierror.New(ctx, apierror.WrongCode, "The code is not right.")}
	case errors.Is(err, ErrExpired):
		return response{status: http.StatusBadRequest, body: apierror.New(ctx, apierror.SignInExpired, "Start signing in again.")}
	case errors.Is(err, ErrLockedOut):
		return response{status: http.StatusForbidden, body: apierror.New(ctx, apierror.SignInLocked, "This account is locked.")}
	case errors.Is(err, ErrLastMethod):
		return response{status: http.StatusConflict, body: apierror.New(ctx, apierror.LastSignInMethod, "You could not sign in without this.")}
	case errors.Is(err, ErrPasswordRules):
		return response{status: http.StatusUnprocessableEntity, body: apierror.New(ctx, apierror.PasswordNotAccepted, "The password does not meet the rules.")}
	case errors.Is(err, ErrAccountExists):
		return response{status: http.StatusConflict, body: apierror.New(ctx, apierror.AccountExists, "You already have an account.")}
	case errors.Is(err, ErrSignUpClosed):
		return response{status: http.StatusForbidden, body: apierror.New(ctx, apierror.SignUpClosed, "Accounts cannot be created right now.")}
	case errors.Is(err, ErrNoMail):
		return response{status: http.StatusServiceUnavailable, body: apierror.New(ctx, apierror.ProviderNotConfigured, "This server does not send email.")}
	case errors.Is(err, ErrInvalid):
		return response{status: http.StatusUnprocessableEntity, body: apierror.New(ctx, apierror.ValidationFailed, "The request is not valid for this step.")}
	case errors.Is(err, ErrUnavailable):
		return response{status: http.StatusServiceUnavailable, body: apierror.New(ctx, apierror.ServiceUnavailable, "Signing in is unavailable. Try again shortly.")}
	}
	return response{status: http.StatusInternalServerError, err: err}
}

// visitor is the address the web app forwarded, when it is one.
func visitor(address *string) string {
	if address != nil {
		if ip := net.ParseIP(*address); ip != nil {
			return ip.String()
		}
	}
	return "unknown"
}

func toAPI(s Step) oapi.SignInStep {
	out := oapi.SignInStep{Next: oapi.SignInNext(s.Next)}
	if s.State != "" {
		out.State = &s.State
	}
	if s.Next == NextPasskey {
		out.PasswordAllowed = &s.PasswordAllowed
	}
	if s.WebAuthn != nil {
		out.WebauthnOptions = &s.WebAuthn
	}
	if s.CallbackURL != "" {
		out.CallbackUrl = &s.CallbackURL
	}
	if p := s.Profile; p != nil {
		out.Provider = &oapi.SignInProviderIdentity{Provider: oapi.SignInProvider(p.Kind), SignUpOpen: p.SignUpOpen,
			Email: optional(p.Email), GivenName: optional(p.GivenName), FamilyName: optional(p.FamilyName)}
	}
	if len(s.SetupMethods) > 0 {
		methods := make([]oapi.SignInSetupMethod, len(s.SetupMethods))
		for i, m := range s.SetupMethods {
			methods[i] = oapi.SignInSetupMethod(m)
		}
		out.SetupMethods = &methods
	}
	return out
}

func badBody(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request body is missing.")
}

// StartSignIn starts a sign-in with an email address.
func (h *Handler) StartSignIn(ctx context.Context, req oapi.StartSignInRequestObject) (oapi.StartSignInResponseObject, error) {
	if req.Body == nil {
		return oapi.StartSignIn400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		if b.State != nil {
			return h.service.StartConnect(ctx, address, *b.State, b.AuthRequestId, b.LoginName)
		}
		return h.service.Start(ctx, address, b.AuthRequestId, b.LoginName)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.StartSignIn200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.StartSignIn400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartSignIn403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.StartSignIn404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartSignIn422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartSignIn429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartSignIn503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckSignInPassword checks the password.
func (h *Handler) CheckSignInPassword(ctx context.Context, req oapi.CheckSignInPasswordRequestObject) (oapi.CheckSignInPasswordResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckSignInPassword400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.Password(ctx, address, b.State, b.Password)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.CheckSignInPassword200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.CheckSignInPassword400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.CheckSignInPassword403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckSignInPassword404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckSignInPassword422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckSignInPassword429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckSignInPassword503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckSignInPasskey checks a passkey or a security key.
func (h *Handler) CheckSignInPasskey(ctx context.Context, req oapi.CheckSignInPasskeyRequestObject) (oapi.CheckSignInPasskeyResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckSignInPasskey400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.Passkey(ctx, address, b.State, b.Credential)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.CheckSignInPasskey200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.CheckSignInPasskey400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.CheckSignInPasskey403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckSignInPasskey404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckSignInPasskey422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckSignInPasskey429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckSignInPasskey503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckSignInCode checks an authenticator app code.
func (h *Handler) CheckSignInCode(ctx context.Context, req oapi.CheckSignInCodeRequestObject) (oapi.CheckSignInCodeResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckSignInCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.Code(ctx, address, b.State, b.Code)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.CheckSignInCode200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.CheckSignInCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.CheckSignInCode403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckSignInCode404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckSignInCode422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckSignInCode429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckSignInCode503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// StartSignInSetup starts adding a second step while signing in.
func (h *Handler) StartSignInSetup(ctx context.Context, req oapi.StartSignInSetupRequestObject) (oapi.StartSignInSetupResponseObject, error) {
	if req.Body == nil {
		return oapi.StartSignInSetup400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		setup, err := h.service.StartSetup(ctx, visitor(req.Params.WritClientAddress), req.Body.State, Method(req.Body.Method))
		if err == nil {
			return oapi.StartSignInSetup200JSONResponse(toSetup(setup)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.StartSignInSetup400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartSignInSetup403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.StartSignInSetup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartSignInSetup422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartSignInSetup429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartSignInSetup503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// FinishSignInSetup adds the second step and goes on with the sign-in.
func (h *Handler) FinishSignInSetup(ctx context.Context, req oapi.FinishSignInSetupRequestObject) (oapi.FinishSignInSetupResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishSignInSetup400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		var credential map[string]any
		if b.Credential != nil {
			credential = *b.Credential
		}
		return h.service.FinishSetup(ctx, address, b.State, deref(b.Code), credential)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.FinishSignInSetup200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.FinishSignInSetup400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.FinishSignInSetup403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.FinishSignInSetup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.FinishSignInSetup422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.FinishSignInSetup429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.FinishSignInSetup503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
