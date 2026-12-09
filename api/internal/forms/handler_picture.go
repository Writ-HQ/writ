package forms

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// SetSignupFormPicture gives a form its picture (decision 0045).
func (h *Handler) SetSignupFormPicture(ctx context.Context, req oapi.SetSignupFormPictureRequestObject) (oapi.SetSignupFormPictureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var data []byte
	if req.Body != nil {
		// One byte past the limit, to tell a file at the limit from one
		// over it, without reading a larger one whole.
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxPictureBytes+1)); err != nil {
			return oapi.SetSignupFormPicture400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "file"))}, nil
		}
	}
	f, err := h.service.SetPicture(ctx, user, m, req.FormId, data)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SetSignupFormPicture403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SetSignupFormPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SetSignupFormPicture422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SetSignupFormPicture503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SetSignupFormPicture200JSONResponse(toAPIForm(f)), nil
}

// RemoveSignupFormPicture takes a form's picture away.
func (h *Handler) RemoveSignupFormPicture(ctx context.Context, req oapi.RemoveSignupFormPictureRequestObject) (oapi.RemoveSignupFormPictureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.service.RemovePicture(ctx, user, m, req.FormId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RemoveSignupFormPicture403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RemoveSignupFormPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RemoveSignupFormPicture200JSONResponse(toAPIForm(f)), nil
}

// GetPublicSignupFormPicture sends an open form's picture.
func (h *Handler) GetPublicSignupFormPicture(ctx context.Context, req oapi.GetPublicSignupFormPictureRequestObject) (oapi.GetPublicSignupFormPictureResponseObject, error) {
	f, err := h.service.PublicPicture(ctx, req.Params.Key)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.GetPublicSignupFormPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	noStore := "no-store"
	if f.URL != "" {
		return oapi.GetPublicSignupFormPicture303Response{
			Headers: oapi.GetPublicSignupFormPicture303ResponseHeaders{Location: f.URL, CacheControl: noStore},
		}, nil
	}
	return oapi.GetPublicSignupFormPicture200ImagejpegResponse{
		Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)),
		Headers: oapi.GetPublicSignupFormPicture200ResponseHeaders{CacheControl: &noStore},
	}, nil
}
