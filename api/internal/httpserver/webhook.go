package httpserver

import (
	"bytes"
	"io"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/social"
)

// metaWebhookPath is where Meta sends messages (decision 0024).
const metaWebhookPath = "/v1/webhooks/meta"

// CaptureWebhookBody keeps the body of Meta's webhook as it arrived, for
// checking its signature (social.RawBody), and hands the same bytes on to
// be decoded. A body over social.MaxWebhookBytes is refused.
func CaptureWebhookBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != metaWebhookPath {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, social.MaxWebhookBytes+1))
		if err != nil {
			WriteError(w, r, http.StatusBadRequest, apierror.BadRequest, "The request body could not be read.")
			return
		}
		if len(body) > social.MaxWebhookBytes {
			WriteError(w, r, http.StatusBadRequest, apierror.BadRequest, "The request body is too large.")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r.WithContext(social.WithRawBody(r.Context(), body)))
	})
}
