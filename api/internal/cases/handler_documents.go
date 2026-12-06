package cases

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListCaseDocuments lists a case's documents.
func (h *Handler) ListCaseDocuments(ctx context.Context, req oapi.ListCaseDocumentsRequestObject) (oapi.ListCaseDocumentsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCaseDocuments403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCaseDocuments400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	page, next, err := h.service.ListDocuments(ctx, user, m, uuid.UUID(req.CaseId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCaseDocuments400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCaseDocuments403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListCaseDocuments404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseDocumentList{Data: make([]oapi.CaseDocument, len(page))}
	for i, d := range page {
		out.Data[i] = toAPIDocument(d)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCaseDocuments200JSONResponse(out), nil
}

// AddCaseDocument keeps a file on a case.
func (h *Handler) AddCaseDocument(ctx context.Context, req oapi.AddCaseDocumentRequestObject) (oapi.AddCaseDocumentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.AddCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var data []byte
	if req.Body != nil {
		// One byte past the limit, to tell a file at the limit from one
		// over it, without reading a larger one whole.
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxDocumentBytes+1)); err != nil {
			return oapi.AddCaseDocument400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "file")}, nil
		}
	}
	d, err := h.service.AddDocument(ctx, user, m, uuid.UUID(req.CaseId), req.Params.Name, data)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.AddCaseDocument422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.AddCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.AddCaseDocument404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrNoFiles):
		return oapi.AddCaseDocument503JSONResponse{ServiceUnavailableJSONResponse: noFiles(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.AddCaseDocument201JSONResponse(toAPIDocument(d)), nil
}

// DownloadCaseDocument sends a link to a document, or the document.
func (h *Handler) DownloadCaseDocument(ctx context.Context, req oapi.DownloadCaseDocumentRequestObject) (oapi.DownloadCaseDocumentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.DownloadCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	f, err := h.service.DocumentFileOf(ctx, user, m, uuid.UUID(req.CaseId), uuid.UUID(req.DocumentId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DownloadCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DownloadCaseDocument404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrNotReady):
		return oapi.DownloadCaseDocument409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict,
			"The document cannot be opened: its malware scan has not passed."))}, nil
	case errors.Is(err, ErrNoFiles):
		return oapi.DownloadCaseDocument503JSONResponse{ServiceUnavailableJSONResponse: noFiles(ctx)}, nil
	case err != nil:
		return nil, err
	}
	noStore := "no-store"
	if f.URL != "" {
		return oapi.DownloadCaseDocument303Response{
			Headers: oapi.DownloadCaseDocument303ResponseHeaders{Location: f.URL, CacheControl: noStore},
		}, nil
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": f.FileName})
	return oapi.DownloadCaseDocument200ApplicationoctetStreamResponse{
		Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)),
		Headers: oapi.DownloadCaseDocument200ResponseHeaders{CacheControl: &noStore, ContentDisposition: &disposition},
	}, nil
}

// DeleteCaseDocument deletes a document from a case.
func (h *Handler) DeleteCaseDocument(ctx context.Context, req oapi.DeleteCaseDocumentRequestObject) (oapi.DeleteCaseDocumentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseDelete) {
		return oapi.DeleteCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	err = h.service.DeleteDocument(ctx, user, m, uuid.UUID(req.CaseId), uuid.UUID(req.DocumentId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteCaseDocument403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteCaseDocument404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteCaseDocument204Response{}, nil
}

func noFiles(ctx context.Context) oapi.ServiceUnavailableJSONResponse {
	return oapi.ServiceUnavailableJSONResponse(apierror.New(ctx, apierror.ProviderNotConfigured,
		"This server is not set up to keep files."))
}

func toAPIDocument(d Document) oapi.CaseDocument {
	return oapi.CaseDocument{
		Id: openapi_types.UUID(d.ID), Name: d.Name, ContentType: oapi.CaseDocumentContentType(d.ContentType),
		ByteSize: d.ByteSize, ScanStatus: oapi.CaseDocumentScanStatus(d.ScanStatus), UploadedBy: teammate(d.UploadedBy),
		CreatedAt: d.CreatedAt.UTC(),
	}
}
