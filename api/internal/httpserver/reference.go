package httpserver

import (
	"context"

	"github.com/Writ-HQ/writ/api/internal/apispec"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// GetPublicOpenAPI serves the public API reference (decision 0060), in
// every environment. Unlike /docs it describes only what an API key may
// call, so it is the document to give an integration.
func (api) GetPublicOpenAPI(context.Context, oapi.GetPublicOpenAPIRequestObject) (oapi.GetPublicOpenAPIResponseObject, error) {
	doc, err := apispec.Public()
	if err != nil {
		return nil, err
	}
	return oapi.GetPublicOpenAPI200JSONResponse(doc), nil
}
