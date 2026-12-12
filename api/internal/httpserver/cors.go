package httpserver

import (
	"net/http"
	"strings"
)

// browserPaths are the public operations that the web app's own pages
// call from the visitor's browser: a signup form, its confirmation link,
// and an unsubscribe link; and the basemap's tiles, under mapTilesPrefix,
// which the map page's browser loads (decision 0075). They are on the API's address, not the web
// app's, so the browser asks first (CORS). Everything else is called
// with a token, by the web app's server, and gets no CORS headers.
var browserPaths = map[string]bool{
	"/v1/signup-form":    true,
	"/v1/signup":         true,
	"/v1/signup/confirm": true,
	"/v1/unsubscribe":    true,
}

// CORS lets pages from origin, and no other, call the browserPaths. It
// answers the browser's preflight request itself, before rate limiting
// and authentication. An empty origin allows none.
//
// No credentials are allowed: these operations take no cookies and no
// token.
func CORS(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if origin == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !browserPaths[r.URL.Path] && !strings.HasPrefix(r.URL.Path, mapTilesPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Add("Vary", "Origin")
			if r.Header.Get("Origin") != origin {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Expose-Headers", "Retry-After")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Add("Vary", "Access-Control-Request-Method")
				h.Add("Vary", "Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", "GET, POST")
				h.Set("Access-Control-Allow-Headers", "Content-Type")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
