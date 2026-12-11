package signin

import (
	"context"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The password reset operations (decision 0069, phase 3).

// RequestPasswordReset emails a link to choose a new password.
func (h *Handler) RequestPasswordReset(ctx context.Context, req oapi.RequestPasswordResetRequestObject) (oapi.RequestPasswordResetResponseObject, error) {
	if req.Body == nil {
		return oapi.RequestPasswordReset400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		err := h.service.RequestReset(ctx, visitor(req.Params.WritClientAddress), req.Body.LoginName, string(req.Body.Language))
		if err == nil {
			return oapi.RequestPasswordReset204Response{}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.RequestPasswordReset400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.RequestPasswordReset404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.RequestPasswordReset422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.RequestPasswordReset429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.RequestPasswordReset503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// CheckPasswordReset checks a reset link.
func (h *Handler) CheckPasswordReset(ctx context.Context, req oapi.CheckPasswordResetRequestObject) (oapi.CheckPasswordResetResponseObject, error) {
	if req.Body == nil {
		return oapi.CheckPasswordReset400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		rules, err := h.service.CheckReset(ctx, visitor(req.Params.WritClientAddress), req.Body.Token)
		if err == nil {
			return oapi.CheckPasswordReset200JSONResponse{
				MinLength: rules.MinLength, Uppercase: rules.Uppercase, Lowercase: rules.Lowercase, Number: rules.Number, Symbol: rules.Symbol,
			}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.CheckPasswordReset400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.CheckPasswordReset404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.CheckPasswordReset422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.CheckPasswordReset429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.CheckPasswordReset503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}

// ResetPassword sets a new password.
func (h *Handler) ResetPassword(ctx context.Context, req oapi.ResetPasswordRequestObject) (oapi.ResetPasswordResponseObject, error) {
	if req.Body == nil {
		return oapi.ResetPassword400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	r, ok := h.guard(ctx, req.Params.WritSignInKey)
	if ok {
		err := h.service.ResetPassword(ctx, visitor(req.Params.WritClientAddress), req.Body.Token, req.Body.Password, string(req.Body.Language))
		if err == nil {
			return oapi.ResetPassword204Response{}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.ResetPassword400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusNotFound:
		return oapi.ResetPassword404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.ResetPassword422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.ResetPassword429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	case http.StatusServiceUnavailable:
		return oapi.ResetPassword503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	}
	return nil, r.err
}
