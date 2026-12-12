package signin

import (
	"context"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Creating an account (decision 0069, phase 4).

// ReadSignInRequest says what the visitor came for.
func (h *Handler) ReadSignInRequest(ctx context.Context, req oapi.ReadSignInRequestRequestObject) (oapi.ReadSignInRequestResponseObject, error) {
	if req.Body == nil {
		return oapi.ReadSignInRequest400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		got, err := h.service.ReadRequest(ctx, visitor(req.Params.WritClientAddress), req.Body.AuthRequestId)
		if err == nil {
			return oapi.ReadSignInRequest200JSONResponse{Create: got.Create, SignUpOpen: got.SignUpOpen, Providers: toProviders(got.Providers)}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.ReadSignInRequest400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.ReadSignInRequest404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.ReadSignInRequest422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.ReadSignInRequest429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.ReadSignInRequest503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// StartSignUp emails a code to create an account.
func (h *Handler) StartSignUp(ctx context.Context, req oapi.StartSignUpRequestObject) (oapi.StartSignUpResponseObject, error) {
	if req.Body == nil {
		return oapi.StartSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		state, err := h.service.StartSignUp(ctx, visitor(req.Params.WritClientAddress), req.Body.AuthRequestId, deref(req.Body.Invitation), NewAccount{
			Email: req.Body.Email, GivenName: req.Body.GivenName, FamilyName: req.Body.FamilyName, Language: string(req.Body.Language),
			Terms: req.Body.TermsVersion,
		})
		if err == nil {
			return oapi.StartSignUp200JSONResponse{State: state}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.StartSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.StartSignUp403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.StartSignUp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartSignUp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartSignUp429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartSignUp503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckSignUpCode checks the emailed code.
func (h *Handler) CheckSignUpCode(ctx context.Context, req oapi.CheckSignUpCodeRequestObject) (oapi.CheckSignUpCodeResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckSignUpCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		state, rules, err := h.service.SignUpCode(ctx, visitor(req.Params.WritClientAddress), req.Body.State, req.Body.Code)
		if err == nil {
			return oapi.CheckSignUpCode200JSONResponse{State: state, PasswordRules: toRules(rules)}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.CheckSignUpCode400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckSignUpCode404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckSignUpCode422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckSignUpCode429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckSignUpCode503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// FinishSignUp creates the account.
func (h *Handler) FinishSignUp(ctx context.Context, req oapi.FinishSignUpRequestObject) (oapi.FinishSignUpResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		step, err := h.service.FinishSignUp(ctx, visitor(req.Params.WritClientAddress), req.Body.State, req.Body.Password)
		if err == nil {
			return oapi.FinishSignUp200JSONResponse(toAPI(step)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.FinishSignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusForbidden:
		return oapi.FinishSignUp403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.FinishSignUp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.FinishSignUp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.FinishSignUp429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.FinishSignUp503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

func toRules(r PasswordRules) oapi.PasswordRules {
	return oapi.PasswordRules{MinLength: r.MinLength, Uppercase: r.Uppercase, Lowercase: r.Lowercase, Number: r.Number, Symbol: r.Symbol}
}
