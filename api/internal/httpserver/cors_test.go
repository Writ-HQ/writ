package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/health"
)

const webOrigin = "https://app.example.test"

func corsRequest(t *testing.T, h http.Handler, method, path, origin string, preflight bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	req.RemoteAddr = "192.0.2.1:1234"
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if preflight {
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "content-type")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCORSAllowsOnlyTheWebAppOnPublicPages(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := CORS(webOrigin)(ok)

	rec := corsRequest(t, h, http.MethodGet, "/v1/signup-form?key=abcdefghjkmn", webOrigin, false)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != webOrigin ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("from the web app = %d, headers %v", rec.Code, rec.Header())
	}
	if rec.Header().Get("Vary") != "Origin" {
		t.Errorf("Vary = %q", rec.Header().Get("Vary"))
	}
	for _, tt := range []struct{ name, path, origin string }{
		{"another site", "/v1/signup", "https://elsewhere.example.test"},
		{"no origin", "/v1/unsubscribe", ""},
		{"an operation the browser does not call", "/v1/me", webOrigin},
	} {
		rec := corsRequest(t, h, http.MethodGet, tt.path, tt.origin, false)
		if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s = %d, Allow-Origin %q", tt.name, rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
		}
	}

	// Nothing is allowed when no origin is set.
	rec = corsRequest(t, CORS("")(ok), http.MethodGet, "/v1/signup", webOrigin, false)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("with no origin set, Allow-Origin = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSPreflightIsAnsweredBeforeLimitsAndAuthentication(t *testing.T) {
	hh := health.New(discardLogger())
	// A limiter that refuses everything: the preflight never reaches it.
	limiter := &countingLimiter{n: 0}
	r := NewRouter(discardLogger(), stubAuthenticator{}, stubResolver{}, stubHandlers(hh),
		Options{Limiter: limiter, WebOrigin: webOrigin})

	for _, path := range []string{"/v1/signup", "/v1/signup/confirm", "/v1/unsubscribe", "/v1/signup-form"} {
		rec := corsRequest(t, r, http.MethodOptions, path, webOrigin, true)
		h := rec.Header()
		if rec.Code != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != webOrigin ||
			h.Get("Access-Control-Allow-Methods") != "GET, POST" || h.Get("Access-Control-Allow-Headers") != "Content-Type" {
			t.Errorf("preflight for %s = %d, headers %v", path, rec.Code, h)
		}
	}
	if len(limiter.counts) != 0 {
		t.Errorf("preflights were counted: %v", limiter.counts)
	}

	// From another site, or for anything else, there is no preflight
	// answer: the request goes on and is refused like any other.
	if rec := corsRequest(t, r, http.MethodOptions, "/v1/signup", "https://elsewhere.example.test", true); rec.Code == http.StatusNoContent ||
		rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("preflight from another site = %d, headers %v", rec.Code, rec.Header())
	}
	if rec := corsRequest(t, r, http.MethodOptions, "/v1/me", webOrigin, true); rec.Code == http.StatusNoContent {
		t.Errorf("preflight for /v1/me = %d", rec.Code)
	}
}

// The map page's browser loads the basemap's tiles from the API.
func TestCORSAllowsTheMapTiles(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := CORS(webOrigin)(ok)
	if rec := corsRequest(t, h, http.MethodGet, "/v1/map-tiles/3/2/2", webOrigin, false); rec.Header().Get("Access-Control-Allow-Origin") != webOrigin {
		t.Errorf("a tile, from the web app: Allow-Origin %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec := corsRequest(t, h, http.MethodGet, "/v1/map-tiles/3/2/2", "https://elsewhere.example.test", false); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a tile, from another site: Allow-Origin %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

// Without its CORS headers a public page works in every test that is not a
// browser on another address, and fails for every visitor. So each public
// operation (publicOperations matches the spec) says who calls it.
func TestEveryPublicOperationSaysWhetherBrowsersCallIt(t *testing.T) {
	servers := map[string]bool{
		"/healthz":                true,
		"/readyz":                 true,
		"/v1/openapi.json":        true,
		"/v1/signup-form/picture": true, // an <img>, which needs no CORS
		"/v1/webhooks/meta":       true,
		"/v1/webhooks/billing":    true,
		"/v1/error-reports":       true, // the web app's server
	}
	public := map[string]bool{}
	for _, op := range publicOperations {
		_, path, _ := strings.Cut(op, " ")
		public[path] = true
		if strings.HasPrefix(path, mapTilesPrefix) || strings.HasPrefix(path, "/v1/sign-in/") {
			continue
		}
		if browserPaths[path] == servers[path] {
			t.Errorf("%s: add it to browserPaths if a page calls it from the browser, or to this test's servers if not", path)
		}
	}
	for path := range browserPaths {
		if !public[path] {
			t.Errorf("%s is in browserPaths but is not a public operation", path)
		}
	}
}
