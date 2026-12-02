package httpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/social"
)

func TestCaptureWebhookBody(t *testing.T) {
	var gotRaw, gotBody string
	var hadRaw bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := social.RawBody(r.Context())
		hadRaw, gotRaw = ok, string(raw)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	})
	h := CaptureWebhookBody(next)
	send := func(method, path, body string) int {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	body := `{"object":"page","entry":[]}`
	if code := send(http.MethodPost, "/v1/webhooks/meta", body); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !hadRaw || gotRaw != body || gotBody != body {
		t.Errorf("raw = %v %q, body passed on = %q", hadRaw, gotRaw, gotBody)
	}

	// Other requests are left alone.
	if code := send(http.MethodPost, "/v1/signup", body); code != http.StatusOK || hadRaw || gotBody != body {
		t.Errorf("another path: status %d, raw kept %v, body %q", code, hadRaw, gotBody)
	}

	big := strings.Repeat("a", social.MaxWebhookBytes+1)
	if code := send(http.MethodPost, "/v1/webhooks/meta", big); code != http.StatusBadRequest {
		t.Errorf("a body over the limit = %d, want 400", code)
	}
}
