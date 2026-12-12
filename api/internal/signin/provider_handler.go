package signin

import (
	"context"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Signing in with Google, Microsoft or Facebook (decision 0069, phase 5).

func toProviders(list []Provider) []oapi.SignInProvider {
	out := make([]oapi.SignInProvider, len(list))
	for i, p := range list {
		out[i] = oapi.SignInProvider(p.Kind)
	}
	return out
}

func toLinks(links []Link) []oapi.SignInMethodProvider {
	out := make([]oapi.SignInMethodProvider, len(links))
	for i, l := range links {
		out[i] = oapi.SignInMethodProvider{Id: l.id(), Name: l.UserName}
		if l.Kind != "" {
			kind := oapi.SignInProvider(l.Kind)
			out[i].Provider = &kind
		}
	}
	return out
}

// StartSignInProvider starts signing in with a provider.
func (h *Handler) StartSignInProvider(ctx context.Context, req oapi.StartSignInProviderRequestObject) (oapi.StartSignInProviderResponseObject, error) {
	if req.Body == nil {
		return oapi.StartSignInProvider400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		state, url, err := h.service.StartProvider(ctx, visitor(req.Params.WritClientAddress), req.Body.AuthRequestId,
			ProviderKind(req.Body.Provider), string(req.Body.Language))
		if err == nil {
			return oapi.StartSignInProvider200JSONResponse{State: state, Url: url}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.StartSignInProvider400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartSignInProvider403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.StartSignInProvider404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartSignInProvider422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartSignInProvider429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartSignInProvider503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// FinishSignInProvider goes on once the provider sent the visitor back.
func (h *Handler) FinishSignInProvider(ctx context.Context, req oapi.FinishSignInProviderRequestObject) (oapi.FinishSignInProviderResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishSignInProvider400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.FinishProvider(ctx, address, b.State, b.Attempt, Intent{ID: b.IntentId, Token: b.IntentToken})
	})
	switch r.status {
	case http.StatusOK:
		return oapi.FinishSignInProvider200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.FinishSignInProvider400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.FinishSignInProvider403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.FinishSignInProvider404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.FinishSignInProvider422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.FinishSignInProvider429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.FinishSignInProvider503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// StartProviderSignUp creates an account connected to the provider's.
func (h *Handler) StartProviderSignUp(ctx context.Context, req oapi.StartProviderSignUpRequestObject) (oapi.StartProviderSignUpResponseObject, error) {
	if req.Body == nil {
		return oapi.StartProviderSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.StartProviderSignUp(ctx, address, b.State, deref(b.Invitation), NewAccount{
			Email: b.Email, GivenName: b.GivenName, FamilyName: b.FamilyName, Language: string(b.Language), Terms: b.TermsVersion,
		})
	})
	switch r.status {
	case http.StatusOK:
		return oapi.StartProviderSignUp200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.StartProviderSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartProviderSignUp403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.StartProviderSignUp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusConflict:
		return oapi.StartProviderSignUp409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartProviderSignUp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartProviderSignUp429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartProviderSignUp503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckProviderSignUpCode checks the emailed code and creates the account.
func (h *Handler) CheckProviderSignUpCode(ctx context.Context, req oapi.CheckProviderSignUpCodeRequestObject) (oapi.CheckProviderSignUpCodeResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckProviderSignUpCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	b := req.Body
	r := h.run(ctx, req.Params.WritSignInKey, req.Params.WritClientAddress, func(address string) (Step, error) {
		return h.service.ProviderSignUpCode(ctx, address, b.State, b.Code)
	})
	switch r.status {
	case http.StatusOK:
		return oapi.CheckProviderSignUpCode200JSONResponse(r.step), nil
	case http.StatusBadRequest:
		return oapi.CheckProviderSignUpCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.CheckProviderSignUpCode403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckProviderSignUpCode404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckProviderSignUpCode422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckProviderSignUpCode429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckProviderSignUpCode503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}
