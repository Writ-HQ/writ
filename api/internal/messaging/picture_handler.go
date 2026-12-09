package messaging

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The mailing picture operations (decision 0052).

// GetMailingPicture sends a mailing's picture, for the team to see.
func (h *Handler) GetMailingPicture(ctx context.Context, req oapi.GetMailingPictureRequestObject) (oapi.GetMailingPictureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.service.PictureFile(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetMailingPicture403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetMailingPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	noStore := "no-store"
	if f.URL != "" {
		return oapi.GetMailingPicture303Response{Headers: oapi.GetMailingPicture303ResponseHeaders{Location: f.URL, CacheControl: noStore}}, nil
	}
	return oapi.GetMailingPicture200ImagejpegResponse{
		Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)),
		Headers: oapi.GetMailingPicture200ResponseHeaders{CacheControl: &noStore},
	}, nil
}

// SetMailingPicture gives a draft its picture.
func (h *Handler) SetMailingPicture(ctx context.Context, req oapi.SetMailingPictureRequestObject) (oapi.SetMailingPictureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var data []byte
	if req.Body != nil {
		// One byte past the limit, to tell a file at the limit from one
		// over it, without reading a larger one whole.
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxPictureBytes+1)); err != nil {
			return oapi.SetMailingPicture400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "file"))}, nil
		}
	}
	ml, err := h.service.SetPicture(ctx, user, m, req.MailingId, data)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SetMailingPicture403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SetMailingPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.SetMailingPicture409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SetMailingPicture422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SetMailingPicture503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SetMailingPicture200JSONResponse(toAPIMailing(ml)), nil
}

// RemoveMailingPicture takes a draft's picture away.
func (h *Handler) RemoveMailingPicture(ctx context.Context, req oapi.RemoveMailingPictureRequestObject) (oapi.RemoveMailingPictureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	ml, err := h.service.RemovePicture(ctx, user, m, req.MailingId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RemoveMailingPicture403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RemoveMailingPicture404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.RemoveMailingPicture409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RemoveMailingPicture200JSONResponse(toAPIMailing(ml)), nil
}
