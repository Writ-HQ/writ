package maptiles

import (
	"bytes"
	"context"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// cacheControl lets browsers keep tiles a day: they change only when the
// basemap file is replaced.
const cacheControl = "public, max-age=86400"

// Handler implements GetMapTile. A nil basemap answers 503.
type Handler struct {
	basemap *Basemap
}

// NewHandler returns a Handler for a basemap, which may be nil.
func NewHandler(b *Basemap) *Handler { return &Handler{basemap: b} }

// GetMapTile serves one tile of the basemap.
func (h *Handler) GetMapTile(ctx context.Context, req oapi.GetMapTileRequestObject) (oapi.GetMapTileResponseObject, error) {
	if h == nil || h.basemap == nil {
		return oapi.GetMapTile503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(
			apierror.New(ctx, apierror.ProviderNotConfigured, "This server has no basemap."))}, nil
	}
	if req.Z < 0 || req.Z > MaxZoom || req.X < 0 || req.Y < 0 || req.X >= 1<<req.Z || req.Y >= 1<<req.Z {
		return oapi.GetMapTile400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "There is no such tile: z is 0 to 15, and x and y are less than 2 to the power z."))}, nil
	}
	data, compression, found, err := h.basemap.Tile(ctx, uint8(req.Z), uint32(req.X), uint32(req.Y)) //nolint:gosec // checked above
	if err != nil {
		return nil, err
	}
	if !found {
		return oapi.GetMapTile204Response{}, nil
	}
	cache := cacheControl
	out := oapi.GetMapTile200ApplicationvndMapboxVectorTileResponse{
		Body: bytes.NewReader(data), ContentLength: int64(len(data)),
		Headers: oapi.GetMapTile200ResponseHeaders{CacheControl: &cache},
	}
	if compression == CompressionGzip {
		gzip := "gzip"
		out.Headers.ContentEncoding = &gzip
	}
	return out, nil
}
