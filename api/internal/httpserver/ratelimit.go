package httpserver

import (
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// The limits (decision 0021). Requests without a token are counted per
// client address, since that is all there is to go on; requests with
// one are counted per user, because colleagues in one office share an
// address, and the web app's own server calls the API for everyone.
var (
	// AddressLimit applies to each address, for requests that carry no
	// token: public endpoints, and callers who are not signed in.
	AddressLimit = ratelimit.PerMinute(120)
	// UserLimit applies to each signed-in user.
	UserLimit = ratelimit.PerMinute(600)
	// SignupLimit applies to each address, on top of AddressLimit, for
	// asking to join through a signup form: each request sends an email.
	// It allows a tablet at an event, not a script.
	SignupLimit = ratelimit.Limit{Rate: 30, Burst: 30, Period: time.Hour}
	// TileLimit applies to each address for the basemap's tiles, instead
	// of AddressLimit: a map asks for a few dozen at each move, and an
	// office's team shares one address (decision 0075).
	TileLimit = ratelimit.Limit{Rate: 3000, Burst: 600, Period: time.Minute}
)

// mapTilesPrefix starts the basemap's tile paths.
const mapTilesPrefix = "/v1/map-tiles/"

// RateLimitByAddress limits requests without an Authorization header per
// client address, and signups through a form further (SignupLimit). The
// probes are never limited: the load balancer calls them. Nor are
// messages from Meta's webhook, which come from Meta's many addresses in
// bursts and are refused unless signed. hops is the number of trusted
// proxies in front of the API (see clientAddress). A nil limiter limits
// nothing.
//
// Writ's own sign-in is not counted here: the web app's server calls it
// for every visitor, so its connection's address says nothing. The
// signin handler counts the visitor's address the web app forwards, once
// the shared key shows the call is the web app's (decision 0069).
func RateLimitByAddress(logger *slog.Logger, limiter ratelimit.Limiter, hops int) func(http.Handler) http.Handler {
	warn := outageWarning(logger)
	return func(next http.Handler) http.Handler {
		if limiter == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.URL.Path == "/healthz" || r.URL.Path == "/readyz" ||
				(r.Method == http.MethodPost && r.URL.Path == metaWebhookPath) ||
				(r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, signInPrefix)) {
				next.ServeHTTP(w, r)
				return
			}
			address := clientAddress(r, hops)
			if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, mapTilesPrefix) {
				if allowed(w, r, warn, limiter, "tiles", address, TileLimit) {
					next.ServeHTTP(w, r)
				}
				return
			}
			if !allowed(w, r, warn, limiter, "address", address, AddressLimit) {
				return
			}
			if r.Method == http.MethodPost && r.URL.Path == "/v1/signup" &&
				!allowed(w, r, warn, limiter, "signup", address, SignupLimit) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// signInPrefix starts the paths of Writ's own sign-in operations.
const signInPrefix = "/v1/sign-in/"

// RateLimitByUser limits each signed-in user. It runs after Authenticate;
// a request with no user (a public endpoint) passes.
func RateLimitByUser(logger *slog.Logger, limiter ratelimit.Limiter) func(http.Handler) http.Handler {
	warn := outageWarning(logger)
	return func(next http.Handler) http.Handler {
		if limiter == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A request made with an API key is counted by key, so that a
			// tool cannot use up its maker's own allowance.
			if key, ok := auth.APIKeyFromContext(r.Context()); ok {
				if allowed(w, r, warn, limiter, "api_key", key.ID.String(), UserLimit) {
					next.ServeHTTP(w, r)
				}
				return
			}
			user, ok := auth.UserFromContext(r.Context())
			if !ok || allowed(w, r, warn, limiter, "user", user.ID.String(), UserLimit) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

// allowed asks the limiter and, if the request is over the limit, writes
// 429 with Retry-After. If the limiter cannot answer, the request goes
// ahead: an outage of Redis must not become an outage of Writ.
func allowed(w http.ResponseWriter, r *http.Request, warn func(error), limiter ratelimit.Limiter, scope, key string, l ratelimit.Limit) bool {
	d, err := limiter.Allow(r.Context(), scope, key, l)
	if err != nil {
		warn(err)
		return true
	}
	if d.Allowed {
		return true
	}
	seconds := max(1, int(math.Ceil(d.RetryAfter.Seconds())))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	WriteError(w, r, http.StatusTooManyRequests, apierror.RateLimited, "Too many requests. Try again later.")
	return false
}

// outageWarning logs that the limiter is failing, at most once a minute.
// The error names Redis, never a caller.
func outageWarning(logger *slog.Logger) func(error) {
	var last atomic.Int64
	return func(err error) {
		now := time.Now().Unix()
		prev := last.Load()
		if now-prev < 60 || !last.CompareAndSwap(prev, now) {
			return
		}
		logger.Warn("rate limiting unavailable; requests are allowed", "error", err.Error())
	}
}

// clientAddress is the caller's IP address. Behind hops trusted proxies,
// it is the address the outermost of them saw: X-Forwarded-For lists
// addresses with each proxy appending the one it was called from, so the
// trusted entry is hops from the end. Anything earlier in the list was
// written by the caller and could be anything. With hops 0, or a header
// too short, it is the connection's own address.
func clientAddress(r *http.Request, hops int) string {
	if hops > 0 {
		var all []string
		for _, h := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(h, ",") {
				if part = strings.TrimSpace(part); part != "" {
					all = append(all, part)
				}
			}
		}
		if len(all) >= hops {
			return all[len(all)-hops]
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
