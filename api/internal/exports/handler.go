package exports

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the export operations of oapi.StrictServerInterface.
// Permission is checked before anything in the request is read.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("exports: handler reached without an authenticated user")
	errNoMembership = errors.New("exports: handler reached without a resolved tenant")
)

// ListExports lists the tenant's exports.
func (h *Handler) ListExports(ctx context.Context, req oapi.ListExportsRequestObject) (oapi.ListExportsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ExportManage) {
		return oapi.ListExports403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var cursor string
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListExports400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	page, next, err := h.service.ListExports(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListExports400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ExportPage{Data: make([]oapi.Export, len(page))}
	for i, e := range page {
		out.Data[i] = toAPIExport(e)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListExports200JSONResponse(out), nil
}

// CreateExport asks for an export.
func (h *Handler) CreateExport(ctx context.Context, req oapi.CreateExportRequestObject) (oapi.CreateExportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ExportManage) {
		return oapi.CreateExport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var (
		listID   uuid.UUID
		language string
	)
	if b := req.Body; b != nil {
		if b.ListId != nil {
			listID = uuid.UUID(*b.ListId)
		}
		if b.Language != nil {
			language = string(*b.Language)
		}
	}
	e, err := h.service.Create(ctx, user, m, listID, language)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CreateExport422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
				apierror.Detail(invalidErr.Field, apierror.DetailInvalid, invalidErr.Message)))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateExport202JSONResponse(toAPIExport(e)), nil
}

// GetExport returns one export.
func (h *Handler) GetExport(ctx context.Context, req oapi.GetExportRequestObject) (oapi.GetExportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.service.GetExport(ctx, user, m, uuid.UUID(req.ExportId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetExport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetExport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetExport200JSONResponse(toAPIExport(e)), nil
}

// DownloadExport returns an export's file.
func (h *Handler) DownloadExport(ctx context.Context, req oapi.DownloadExportRequestObject) (oapi.DownloadExportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	file, e, err := h.service.File(ctx, user, m, uuid.UUID(req.ExportId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DownloadExport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DownloadExport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrNotReady):
		return oapi.DownloadExport409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(
			apierror.New(ctx, apierror.Conflict, "The file is not ready, the export failed, or the file has expired."))}, nil
	case err != nil:
		return nil, err
	}
	name := "writ-people-" + e.CreatedAt.UTC().Format("2006-01-02") + ".csv"
	if e.ListID != uuid.Nil {
		name = "writ-list-" + e.CreatedAt.UTC().Format("2006-01-02") + ".csv"
	}
	disposition, noStore := `attachment; filename="`+name+`"`, "no-store"
	return oapi.DownloadExport200TextcsvResponse{
		Body:          bytes.NewReader(file),
		ContentLength: int64(len(file)),
		Headers:       oapi.DownloadExport200ResponseHeaders{ContentDisposition: &disposition, CacheControl: &noStore},
	}, nil
}

func userAndMembership(ctx context.Context) (auth.User, tenants.Membership, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoMembership
	}
	return user, m, nil
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func toAPIExport(e Export) oapi.Export {
	out := oapi.Export{
		Id: openapi_types.UUID(e.ID), Status: oapi.ExportStatus(e.Status), Language: oapi.Locale(e.Language),
		PeopleCount: int32p(e.PeopleCount), SizeBytes: int32p(e.SizeBytes),
		ReadyAt: utc(e.ReadyAt), ExpiresAt: utc(e.ExpiresAt), CreatedBy: openapi_types.UUID(e.CreatedBy),
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
	if e.ListID != uuid.Nil {
		id := openapi_types.UUID(e.ListID)
		out.ListId = &id
	}
	if e.Failure != "" {
		f := oapi.ExportFailure(e.Failure)
		out.Failure = &f
	}
	return out
}

func int32p(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(min(*n, MaxFileBytes)) //nolint:gosec // capped at MaxFileBytes
	return &v
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
