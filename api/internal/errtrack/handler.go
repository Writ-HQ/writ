package errtrack

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"unicode/utf8"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack/errtrackdb"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// minKeyLength is the shortest ERROR_REPORT_KEY the handler accepts.
const minKeyLength = 32

// Handler takes the web app's server's reports (POST /v1/error-reports).
type Handler struct {
	db          errtrackdb.DBTX
	key         [32]byte
	on          bool
	environment string
}

// NewHandler returns the intake. key is ERROR_REPORT_KEY; without one of
// at least 32 characters every report is 404, as for an unknown path.
func NewHandler(db errtrackdb.DBTX, key, environment string) *Handler {
	return &Handler{db: db, key: sha256.Sum256([]byte(key)), on: len(key) >= minKeyLength, environment: environment}
}

// CreateErrorReport keeps one error from the web app's server.
func (h *Handler) CreateErrorReport(ctx context.Context, req oapi.CreateErrorReportRequestObject) (oapi.CreateErrorReportResponseObject, error) {
	var key string
	if req.Params.WritErrorReportKey != nil {
		key = *req.Params.WritErrorReportKey
	}
	given := sha256.Sum256([]byte(key))
	if h == nil || !h.on || subtle.ConstantTimeCompare(given[:], h.key[:]) != 1 {
		return oapi.CreateErrorReport404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))}, nil
	}
	if req.Body == nil {
		return oapi.CreateErrorReport400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed."))}, nil
	}
	b := req.Body
	var details []oapi.ErrorDetail
	bad := func(field string) {
		details = append(details, apierror.Detail(field, apierror.DetailInvalid, "The value is not valid."))
	}
	if n := utf8.RuneCountInString(b.Type); n < 1 || n > maxType {
		bad("type")
	}
	switch b.Kind {
	case oapi.Render, oapi.Route, oapi.Action, oapi.Proxy:
	default:
		bad("kind")
	}
	if utf8.RuneCountInString(b.Route) > maxRoute {
		bad("route")
	}
	if b.Release != nil && utf8.RuneCountInString(*b.Release) > maxRelease {
		bad("release")
	}
	if len(b.Frames) > 50 {
		bad("frames")
	}
	frames := make([]errreport.Frame, 0, len(b.Frames))
	for i, f := range b.Frames {
		if utf8.RuneCountInString(f.Function) > maxFrame || utf8.RuneCountInString(f.File) > maxFrame || f.Line < 0 || f.Line > 10_000_000 {
			bad(fmt.Sprintf("frames[%d]", i))
			continue
		}
		frames = append(frames, errreport.Frame{Function: f.Function, File: f.File, Line: f.Line, InApp: f.InApp != nil && *f.InApp})
	}
	if len(details) > 0 {
		return oapi.CreateErrorReport422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The report is not valid.", details...))}, nil
	}
	o := Occurrence{
		Service: ServiceWeb,
		// The kind of request is a fixed word, so it is safe as the summary.
		Captured: errreport.Captured{Level: errreport.LevelError, Type: b.Type, Summary: string(b.Kind), Frames: frames},
		Route:    b.Route, Environment: h.environment,
	}
	if b.Release != nil {
		o.Release = *b.Release
	}
	if _, err := Record(ctx, h.db, o); err != nil {
		return nil, err
	}
	return oapi.CreateErrorReport204Response{}, nil
}
