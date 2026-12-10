package httpserver

import (
	"bytes"
	"io"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// metaWebhookPath is where Meta sends messages (decision 0024),
// stripeWebhookPath where Stripe sends events on the workspaces' accounts
// (decision 0057), and billingWebhookPath where it sends events about
// subscriptions to Writ (decision 0065).
const (
	metaWebhookPath    = "/v1/webhooks/meta"
	stripeWebhookPath  = "/v1/webhooks/stripe"
	billingWebhookPath = "/v1/webhooks/stripe-billing"
)

// CaptureWebhookBody keeps the body of Meta's and Stripe's webhooks as it
// arrived, for checking its signature (social.RawBody, and
// stripehook.RawBody for both of Stripe's),
// and hands the same bytes on to be decoded. A body over
// social.MaxWebhookBytes is refused.
func CaptureWebhookBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || (r.URL.Path != metaWebhookPath && r.URL.Path != stripeWebhookPath && r.URL.Path != billingWebhookPath) {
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
		ctx := social.WithRawBody(r.Context(), body)
		if r.URL.Path == stripeWebhookPath || r.URL.Path == billingWebhookPath {
			ctx = stripehook.WithRawBody(r.Context(), body)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
