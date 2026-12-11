package signin

import (
	"context"
	"errors"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// WithRecorder sets what records changes to people's sign-in methods.
func (h *Handler) WithRecorder(r Recorder) *Handler {
	h.recorder = r
	return h
}

// account is the signed-in person, or the response when there is no
// sign-in service here (503) or no person (a wiring mistake).
func (h *Handler) account(ctx context.Context) (Account, response, bool) {
	if h == nil || h.service == nil || h.recorder == nil {
		return Account{}, response{status: http.StatusServiceUnavailable,
			body: apierror.New(ctx, apierror.ProviderNotConfigured, "This server does not run Writ's own sign-in.")}, false
	}
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return Account{}, response{status: http.StatusInternalServerError,
			err: errors.New("signin: sign-in methods reached without an authenticated user")}, false
	}
	return Account{ID: user.ID, Subject: user.Subject}, response{}, true
}

func toKeys(keys []Key) []oapi.SignInMethodKey {
	out := make([]oapi.SignInMethodKey, len(keys))
	for i, k := range keys {
		out[i] = oapi.SignInMethodKey{Id: k.ID, Name: k.Name}
	}
	return out
}

func toSetup(s Setup) oapi.SignInSetup {
	out := oapi.SignInSetup{State: s.State, Method: oapi.SignInSetupMethod(s.Method)}
	if s.TOTPURI != "" {
		out.TotpUri, out.TotpSecret = &s.TOTPURI, &s.TOTPSecret
	}
	if s.WebAuthn != nil {
		out.WebauthnCreationOptions = &s.WebAuthn
	}
	return out
}

// GetSignInMethods lists the caller's own sign-in methods.
func (h *Handler) GetSignInMethods(ctx context.Context, _ oapi.GetSignInMethodsRequestObject) (oapi.GetSignInMethodsResponseObject, error) {
	who, r, ok := h.account(ctx)
	if ok {
		m, err := h.service.AccountMethods(ctx, who)
		if err == nil {
			add := make([]oapi.SignInSetupMethod, len(m.CanAdd))
			for i, x := range m.CanAdd {
				add[i] = oapi.SignInSetupMethod(x)
			}
			return oapi.GetSignInMethods200JSONResponse{
				Passkeys: toKeys(m.Passkeys), SecurityKeys: toKeys(m.SecurityKeys), AuthenticatorApp: m.App, Providers: toLinks(m.Links), CanAdd: add,
			}, nil
		}
		r = failure(ctx, err)
	}
	if r.status == http.StatusServiceUnavailable {
		return oapi.GetSignInMethods503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	if r.err == nil {
		r.err = errors.New("signin: reading sign-in methods: " + r.body.Message)
	}
	return nil, r.err
}

// ConfirmSignInMethods asks the caller to confirm who they are.
func (h *Handler) ConfirmSignInMethods(ctx context.Context, req oapi.ConfirmSignInMethodsRequestObject) (oapi.ConfirmSignInMethodsResponseObject, error) {
	if req.Body == nil {
		return oapi.ConfirmSignInMethods400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		answer := Confirmation{Password: deref(req.Body.Password), Code: deref(req.Body.Code), Credential: derefMap(req.Body.Credential)}
		step, err := h.service.Confirm(ctx, who, deref(req.Body.State), answer)
		if err == nil {
			return oapi.ConfirmSignInMethods200JSONResponse(toAPI(step)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.ConfirmSignInMethods400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.ConfirmSignInMethods403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.ConfirmSignInMethods422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.ConfirmSignInMethods503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.ConfirmSignInMethods429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, r.err
}

// StartSignInMethod starts adding a sign-in method.
func (h *Handler) StartSignInMethod(ctx context.Context, req oapi.StartSignInMethodRequestObject) (oapi.StartSignInMethodResponseObject, error) {
	if req.Body == nil {
		return oapi.StartSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		setup, err := h.service.AddMethod(ctx, who, req.Body.State, Method(req.Body.Method))
		if err == nil {
			return oapi.StartSignInMethod200JSONResponse(toSetup(setup)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.StartSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartSignInMethod403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartSignInMethod422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartSignInMethod503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartSignInMethod429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, r.err
}

// FinishSignInMethod adds the sign-in method.
func (h *Handler) FinishSignInMethod(ctx context.Context, req oapi.FinishSignInMethodRequestObject) (oapi.FinishSignInMethodResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		err := h.service.FinishMethod(ctx, who, h.recorder, req.Body.State, deref(req.Body.Code), derefMap(req.Body.Credential))
		if err == nil {
			return oapi.FinishSignInMethod204Response{}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.FinishSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.FinishSignInMethod403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.FinishSignInMethod422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.FinishSignInMethod503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.FinishSignInMethod429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, r.err
}

// RemoveSignInMethod removes a sign-in method.
func (h *Handler) RemoveSignInMethod(ctx context.Context, req oapi.RemoveSignInMethodRequestObject) (oapi.RemoveSignInMethodResponseObject, error) {
	if req.Body == nil {
		return oapi.RemoveSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		err := h.service.RemoveMethod(ctx, who, h.recorder, req.Body.State, Method(req.Body.Method), deref(req.Body.Id))
		if err == nil {
			return oapi.RemoveSignInMethod204Response{}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.RemoveSignInMethod400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.RemoveSignInMethod403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusConflict:
		return oapi.RemoveSignInMethod409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.RemoveSignInMethod422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.RemoveSignInMethod503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.RemoveSignInMethod429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, r.err
}

func derefMap(m *map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	return *m
}
