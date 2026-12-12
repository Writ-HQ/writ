package signin

import (
	"context"
	"errors"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func toProfile(p UserProfile) oapi.MyProfile {
	return oapi.MyProfile{GivenName: p.GivenName, FamilyName: p.FamilyName, Email: p.Email}
}

// unexpected is the error for a response these operations do not have.
func unexpected(r response, what string) error {
	if r.err != nil {
		return r.err
	}
	return errors.New("signin: " + what + ": " + r.body.Message)
}

// GetMyProfile reads the caller's name and address.
func (h *Handler) GetMyProfile(ctx context.Context, _ oapi.GetMyProfileRequestObject) (oapi.GetMyProfileResponseObject, error) {
	who, r, ok := h.account(ctx)
	if ok {
		p, err := h.service.MyProfile(ctx, who)
		if err == nil {
			return oapi.GetMyProfile200JSONResponse(toProfile(p)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusServiceUnavailable:
		return oapi.GetMyProfile503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.GetMyProfile429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, unexpected(r, "reading the profile")
}

// UpdateMyProfile changes the caller's name.
func (h *Handler) UpdateMyProfile(ctx context.Context, req oapi.UpdateMyProfileRequestObject) (oapi.UpdateMyProfileResponseObject, error) {
	if req.Body == nil {
		return oapi.UpdateMyProfile400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		p, err := h.service.Rename(ctx, who, req.Body.GivenName, req.Body.FamilyName)
		if err == nil {
			return oapi.UpdateMyProfile200JSONResponse(toProfile(p)), nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.UpdateMyProfile400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.UpdateMyProfile422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.UpdateMyProfile503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.UpdateMyProfile429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, unexpected(r, "changing the name")
}

// StartEmailChange emails a code to the caller's new address.
func (h *Handler) StartEmailChange(ctx context.Context, req oapi.StartEmailChangeRequestObject) (oapi.StartEmailChangeResponseObject, error) {
	if req.Body == nil {
		return oapi.StartEmailChange400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		state, err := h.service.StartEmailChange(ctx, who, req.Body.State, req.Body.Email, string(req.Body.Language))
		if err == nil {
			return oapi.StartEmailChange200JSONResponse{State: state}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.StartEmailChange400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.StartEmailChange422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.StartEmailChange503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.StartEmailChange429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, unexpected(r, "starting an address change")
}

// FinishEmailChange changes the caller's address with the emailed code.
func (h *Handler) FinishEmailChange(ctx context.Context, req oapi.FinishEmailChangeRequestObject) (oapi.FinishEmailChangeResponseObject, error) {
	if req.Body == nil {
		return oapi.FinishEmailChange400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badBody(ctx))}, nil
	}
	who, r, ok := h.account(ctx)
	if ok {
		err := h.service.FinishEmailChange(ctx, who, req.Body.State, req.Body.Code)
		if err == nil {
			return oapi.FinishEmailChange204Response{}, nil
		}
		r = failure(ctx, err)
	}
	switch r.status {
	case http.StatusBadRequest:
		return oapi.FinishEmailChange400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(r.body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.FinishEmailChange422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(r.body)}, nil
	case http.StatusServiceUnavailable:
		return oapi.FinishEmailChange503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(r.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.FinishEmailChange429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: r.body, Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: r.retryAfter}}}, nil
	}
	return nil, unexpected(r, "finishing an address change")
}
