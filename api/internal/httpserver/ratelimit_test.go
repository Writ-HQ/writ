package httpserver

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/health"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// countingLimiter allows each key n requests, or scopeN[scope] when set,
// and records what it was asked about.
type countingLimiter struct {
	mu     sync.Mutex
	n      int
	scopeN map[string]int
	counts map[string]int
	limits map[string]ratelimit.Limit
	err    error
}

func (l *countingLimiter) Allow(_ context.Context, scope, key string, limit ratelimit.Limit) (ratelimit.Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return ratelimit.Decision{}, l.err
	}
	if l.counts == nil {
		l.counts, l.limits = map[string]int{}, map[string]ratelimit.Limit{}
	}
	k := scope + " " + key
	l.counts[k]++
	l.limits[scope] = limit
	n, ok := l.scopeN[scope]
	if !ok {
		n = l.n
	}
	if l.counts[k] > n {
		return ratelimit.Decision{RetryAfter: 1500 * time.Millisecond}, nil
	}
	return ratelimit.Decision{Allowed: true}, nil
}

func limitedRouter(logger *slog.Logger, limiter ratelimit.Limiter, hops int) http.Handler {
	hh := health.New(logger)
	return NewRouter(logger, stubAuthenticator{}, stubResolver{}, stubHandlers(hh), Options{Limiter: limiter, TrustedProxyHops: hops})
}

func send(t *testing.T, h http.Handler, path, remote, forwarded, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	req.RemoteAddr = remote
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRateLimitPerUser(t *testing.T) {
	limiter := &countingLimiter{n: 2}
	r := limitedRouter(discardLogger(), limiter, 0)
	for i := range 2 {
		if rec := send(t, r, "/v1/me", "192.0.2.1:1234", "", "Bearer "+stubToken); rec.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i+1, rec.Code)
		}
	}
	rec := send(t, r, "/v1/me", "192.0.2.1:1234", "", "Bearer "+stubToken)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "2" {
		t.Fatalf("request 3 = %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if body := decodeError(t, rec); body.Code != apierror.RateLimited {
		t.Errorf("code = %s", body.Code)
	}
	// Counted by user, not address: signed-in colleagues behind one
	// address are not limited together.
	if limiter.counts["user "+stubUser.ID.String()] != 3 || limiter.limits["user"] != UserLimit || len(limiter.counts) != 1 {
		t.Errorf("counts = %v", limiter.counts)
	}
}

func TestRateLimitPerAddressWithoutAToken(t *testing.T) {
	limiter := &countingLimiter{n: 1}
	r := limitedRouter(discardLogger(), limiter, 1)
	// Behind one proxy, the address it saw is the last in the header;
	// what the caller wrote before it does not count.
	if rec := send(t, r, "/v1/me", "10.0.0.5:1234", "203.0.113.9, 198.51.100.7", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("first request = %d, want 401", rec.Code)
	}
	if rec := send(t, r, "/v1/me", "10.0.0.5:1234", "198.51.100.8, 198.51.100.7", ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429", rec.Code)
	}
	if limiter.counts["address 198.51.100.7"] != 2 || limiter.limits["address"] != AddressLimit {
		t.Errorf("counts = %v", limiter.counts)
	}
	// Another address has its own count; the probes are never counted.
	if rec := send(t, r, "/v1/me", "10.0.0.5:1234", "198.51.100.9", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("another address = %d, want 401", rec.Code)
	}
	for range 3 {
		if rec := send(t, r, "/healthz", "10.0.0.5:1234", "", ""); rec.Code != http.StatusOK {
			t.Errorf("/healthz = %d", rec.Code)
		}
	}
}

func TestClientAddress(t *testing.T) {
	tests := []struct {
		remote, forwarded string
		hops              int
		want              string
	}{
		{"192.0.2.1:1234", "", 0, "192.0.2.1"},
		{"192.0.2.1:1234", "203.0.113.9", 0, "192.0.2.1"},
		{"10.0.0.5:1234", "203.0.113.9", 1, "203.0.113.9"},
		{"10.0.0.5:1234", "198.51.100.1, 203.0.113.9", 1, "203.0.113.9"},
		{"10.0.0.5:1234", "198.51.100.1, 203.0.113.9, 10.0.0.9", 2, "203.0.113.9"},
		{"10.0.0.5:1234", "", 1, "10.0.0.5"},
		{"[2001:db8::1]:443", "", 0, "2001:db8::1"},
	}
	for _, tt := range tests {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.RemoteAddr = tt.remote
		if tt.forwarded != "" {
			req.Header.Set("X-Forwarded-For", tt.forwarded)
		}
		if got := clientAddress(req, tt.hops); got != tt.want {
			t.Errorf("clientAddress(%q, %q, %d) = %q, want %q", tt.remote, tt.forwarded, tt.hops, got, tt.want)
		}
	}
}

func TestRateLimitFailsOpen(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	r := limitedRouter(logger, &countingLimiter{err: errors.New("redis: connection refused")}, 0)
	for range 3 {
		if rec := send(t, r, "/v1/me", "192.0.2.1:1234", "", "Bearer "+stubToken); rec.Code != http.StatusOK {
			t.Fatalf("with the limiter down = %d, want 200", rec.Code)
		}
	}
	// Warned about, once, without the caller's address.
	if n := strings.Count(logs.String(), "rate limiting unavailable"); n != 1 || strings.Contains(logs.String(), "192.0.2.1") {
		t.Errorf("logs = %s", logs.String())
	}
}

func TestNoLimiterLimitsNothing(t *testing.T) {
	r := limitedRouter(discardLogger(), nil, 0)
	for range 5 {
		if rec := send(t, r, "/v1/me", "192.0.2.1:1234", "", "Bearer "+stubToken); rec.Code != http.StatusOK {
			t.Fatalf("without a limiter = %d", rec.Code)
		}
	}
}

func TestSignupsAreLimitedFurtherPerAddress(t *testing.T) {
	limiter := &countingLimiter{n: 100}
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	h := RateLimitByAddress(discardLogger(), limiter, 0)(accepted)
	post := func(path string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil)
		req.RemoteAddr = "192.0.2.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for range 2 {
		if code := post("/v1/signup?key=abcdefghjkmn"); code != http.StatusAccepted {
			t.Fatalf("signup = %d", code)
		}
	}
	// Following a confirmation link is not a signup.
	if code := post("/v1/signup/confirm"); code != http.StatusAccepted {
		t.Fatalf("confirm = %d", code)
	}
	if limiter.counts["signup 192.0.2.1"] != 2 || limiter.counts["address 192.0.2.1"] != 3 || limiter.limits["signup"] != SignupLimit {
		t.Errorf("counts = %v, limits = %v", limiter.counts, limiter.limits)
	}

	limiter.scopeN = map[string]int{"signup": 2}
	if code := post("/v1/signup?key=abcdefghjkmn"); code != http.StatusTooManyRequests {
		t.Errorf("over the signup limit = %d, want 429", code)
	}
	if code := post("/v1/signup/confirm"); code != http.StatusAccepted {
		t.Errorf("confirm, over the signup limit = %d, want 202", code)
	}
}

// Meta sends from many addresses in bursts, and each message is refused
// unless signed, so its webhook is not counted per address.
func TestMetaWebhookIsNotLimitedByAddress(t *testing.T) {
	limiter := &countingLimiter{n: 1}
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	h := RateLimitByAddress(discardLogger(), limiter, 0)(accepted)
	send := func(method string) int {
		req := httptest.NewRequestWithContext(t.Context(), method, "/v1/webhooks/meta", nil)
		req.RemoteAddr = "192.0.2.7:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for range 3 {
		if code := send(http.MethodPost); code != http.StatusAccepted {
			t.Fatalf("webhook = %d", code)
		}
	}
	if limiter.counts["address 192.0.2.7"] != 0 {
		t.Errorf("the webhook was counted: %v", limiter.counts)
	}
	// The check Meta makes when it is set up is an ordinary public call.
	if code := send(http.MethodGet); code != http.StatusAccepted {
		t.Fatalf("first check = %d", code)
	}
	if code := send(http.MethodGet); code != http.StatusTooManyRequests {
		t.Errorf("second check = %d, want 429", code)
	}
}

// Writ's own sign-in is called by the web app's server for every visitor,
// so it is counted by the signin handler, by the visitor's address.
func TestSignInIsNotLimitedByAddress(t *testing.T) {
	limiter := &countingLimiter{n: 1}
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := RateLimitByAddress(discardLogger(), limiter, 0)(accepted)
	for _, path := range []string{"/v1/sign-in/start", "/v1/sign-in/password", "/v1/sign-in/start", "/v1/sign-in/code"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil)
		req.RemoteAddr = "192.0.2.8:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, rec.Code)
		}
	}
	if limiter.counts["address 192.0.2.8"] != 0 {
		t.Errorf("sign-in was counted: %v", limiter.counts)
	}
}

// A map asks for dozens of tiles at each move, so the basemap's tiles are
// counted on their own, more generously, and not against AddressLimit.
func TestMapTilesHaveTheirOwnLimit(t *testing.T) {
	limiter := &countingLimiter{n: 100}
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	h := RateLimitByAddress(discardLogger(), limiter, 0)(accepted)
	for range 3 {
		if rec := send(t, h, "/v1/map-tiles/12/1170/1500", "192.0.2.1:1234", "", ""); rec.Code != http.StatusAccepted {
			t.Fatalf("tile = %d", rec.Code)
		}
	}
	if limiter.counts["tiles 192.0.2.1"] != 3 || limiter.counts["address 192.0.2.1"] != 0 || limiter.limits["tiles"] != TileLimit {
		t.Errorf("counts = %v, limits = %v", limiter.counts, limiter.limits)
	}
	limiter.scopeN = map[string]int{"tiles": 3}
	if rec := send(t, h, "/v1/map-tiles/12/1170/1501", "192.0.2.1:1234", "", ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("over the tile limit = %d, want 429", rec.Code)
	}
}
