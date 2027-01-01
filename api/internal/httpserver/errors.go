package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// WriteError writes an error response that follows the Error schema. The
// message is for developers and must never contain personal data.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code apierror.Code, message string, details ...oapi.ErrorDetail) {
	body := oapi.Error{
		Code:      code,
		Message:   message,
		RequestId: RequestIDFromContext(r.Context()),
	}
	if len(details) > 0 {
		body.Details = &details
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// An encoding failure here means the client has gone away.
	_ = json.NewEncoder(w).Encode(body)
}

func notFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, apierror.NotFound, "The resource was not found.")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusMethodNotAllowed, apierror.MethodNotAllowed, "The method is not allowed for this resource.")
}

// requestError handles requests the generated code could not decode: bad
// parameters or a malformed body. The underlying error may quote the
// submitted value, so it is neither logged nor returned; only the name of
// the offending parameter is.
func requestError(w http.ResponseWriter, r *http.Request, err error) {
	// A tenant ID that is not a UUID is rejected here, before the tenant
	// middleware sees it. It must look exactly like any other tenant the
	// caller cannot reach.
	if paramName(err) == tenantParam {
		notFound(w, r)
		return
	}
	var details []oapi.ErrorDetail
	if name := paramName(err); name != "" {
		details = append(details, oapi.ErrorDetail{
			Field:   &name,
			Code:    apierror.DetailInvalid,
			Message: "The parameter is missing or invalid.",
		})
	}
	WriteError(w, r, http.StatusBadRequest, apierror.BadRequest, "The request is malformed.", details...)
}

// statusClientClosedRequest is nginx's status for a request whose client
// left before the answer. Nobody receives it; it is for the access log.
const statusClientClosedRequest = 499

// responseError handles errors returned by handlers. Handlers return typed
// responses for expected failures, so an error here is unexpected, except
// when the client left and that stopped the work (a map moved while its
// tiles load), which is nobody's mistake and is not reported.
func responseError(logger *slog.Logger, reporter errreport.Reporter) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if errors.Is(r.Context().Err(), context.Canceled) && errors.Is(err, context.Canceled) {
			w.WriteHeader(statusClientClosedRequest)
			return
		}
		logger.ErrorContext(r.Context(), "handler failed",
			slog.String("request_id", RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
		reportError(reporter, r, err)
		WriteError(w, r, http.StatusInternalServerError, apierror.InternalError, "An unexpected error occurred.")
	}
}

// reportError sends err, the cause of a 500 response, to the error
// tracker. Only 500s are reported: a 4xx is the caller's doing, and the
// 503s are expected (a provider not configured, the identity provider's
// keys unavailable).
func reportError(reporter errreport.Reporter, r *http.Request, err error) {
	reporter.Error(r.Context(), err, reportTags(r))
}

// reportTags are the request's tags for the error tracker: its ID, the
// route pattern (never the raw path), the tenant from the path and the
// signed-in user, both as Writ's UUIDs.
func reportTags(r *http.Request) errreport.Tags {
	tags := errreport.Tags{
		RequestID: RequestIDFromContext(r.Context()),
		Status:    http.StatusInternalServerError,
		TenantID:  chi.URLParam(r, tenantParam),
	}
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		tags.Route = rctx.RoutePattern()
	}
	if user, ok := auth.UserFromContext(r.Context()); ok {
		tags.UserID = user.ID.String()
	}
	return tags
}

func paramName(err error) string {
	var (
		invalidFormat *oapi.InvalidParamFormatError
		required      *oapi.RequiredParamError
		requiredHdr   *oapi.RequiredHeaderError
		tooMany       *oapi.TooManyValuesForParamError
		unmarshal     *oapi.UnmarshalingParamError
		cookie        *oapi.UnescapedCookieParamError
	)
	switch {
	case errors.As(err, &invalidFormat):
		return invalidFormat.ParamName
	case errors.As(err, &required):
		return required.ParamName
	case errors.As(err, &requiredHdr):
		return requiredHdr.ParamName
	case errors.As(err, &tooMany):
		return tooMany.ParamName
	case errors.As(err, &unmarshal):
		return unmarshal.ParamName
	case errors.As(err, &cookie):
		return cookie.ParamName
	}
	return ""
}
