package social

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// UploadSocialMedia takes a picture for posts.
func (h *Handler) UploadSocialMedia(ctx context.Context, req oapi.UploadSocialMediaRequestObject) (oapi.UploadSocialMediaResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var data []byte
	if req.Body != nil {
		// One byte past the limit, to tell a file at the limit from one
		// over it, without reading a larger one whole.
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxPictureBytes+1)); err != nil {
			return oapi.UploadSocialMedia400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "file"))}, nil
		}
	}
	media, err := h.service.UploadMedia(ctx, user, m, data)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UploadSocialMedia403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UploadSocialMedia422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UploadSocialMedia201JSONResponse(oapi.SocialMedia{
		Id: openapi_types.UUID(media.ID), ContentType: oapi.SocialMediaContentTypeImagejpeg, Width: media.Width, Height: media.Height,
		ByteSize: media.ByteSize, CreatedAt: media.CreatedAt.UTC(),
	}), nil
}

// DownloadSocialMedia sends a link to a picture, or the picture.
func (h *Handler) DownloadSocialMedia(ctx context.Context, req oapi.DownloadSocialMediaRequestObject) (oapi.DownloadSocialMediaResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.service.MediaFileOf(ctx, user, m, uuid.UUID(req.MediaId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DownloadSocialMedia403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DownloadSocialMedia404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	noStore := "no-store"
	if f.URL != "" {
		return oapi.DownloadSocialMedia303Response{
			Headers: oapi.DownloadSocialMedia303ResponseHeaders{Location: f.URL, CacheControl: noStore},
		}, nil
	}
	return oapi.DownloadSocialMedia200ImagejpegResponse{
		Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)),
		Headers: oapi.DownloadSocialMedia200ResponseHeaders{CacheControl: &noStore},
	}, nil
}

// pictureInputs turns the API's pictures into the service's.
func pictureInputs(in []oapi.SocialPostPictureInput) []PictureInput {
	out := make([]PictureInput, len(in))
	for i, p := range in {
		out[i] = PictureInput{MediaID: uuid.UUID(p.MediaId), AltText: p.AltText}
	}
	return out
}

func toAPIPictures(in []PostPicture) []oapi.SocialPostPicture {
	out := make([]oapi.SocialPostPicture, len(in))
	for i, p := range in {
		out[i] = oapi.SocialPostPicture{MediaId: openapi_types.UUID(p.MediaID), AltText: p.AltText, Width: p.Width, Height: p.Height}
	}
	return out
}
