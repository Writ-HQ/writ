package httpserver

import (
	"bytes"
	"io"
	"net/http"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// metaWebhookPath is where Meta sends messages (decision 0024),
// stripeWebhookPath where Stripe sends events on the workspaces' accounts
// (decision 0057), and billingWebhookPath where Helcim sends card
// transactions on Writ's own account (decision 0087).
const (
	metaWebhookPath    = "/v1/webhooks/meta"
	stripeWebhookPath  = "/v1/webhooks/stripe"
	billingWebhookPath = "/v1/webhooks/billing"
)

// CaptureWebhookBody keeps the body of Meta's, Stripe's and Helcim's
// webhooks as it arrived, for checking its signature (social.RawBody,
// stripehook.RawBody and billing.RawBody),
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
		switch r.URL.Path {
		case stripeWebhookPath:
			ctx = stripehook.WithRawBody(r.Context(), body)
		case billingWebhookPath:
			ctx = billing.WithRawBody(r.Context(), body)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
