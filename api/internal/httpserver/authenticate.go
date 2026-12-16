package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/apikeys"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/errreport"
)

// Authenticator turns a bearer token into a user. *auth.Service
// implements it.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.User, error)
}

// KeyAuthenticator turns a workspace API key into the member it acts as
// and the key (decision 0056). *apikeys.Service implements it.
type KeyAuthenticator interface {
	Authenticate(ctx context.Context, token string) (auth.User, auth.APIKey, error)
}

// publicOperations are the API operations served without authentication.
// They must be exactly the operations marked `security: []` in
// openapi/openapi.yaml; a test fails if the two disagree. Anything else,
// including a path that does not exist, requires a valid token.
var publicOperations = []string{
	"GET /healthz",
	"GET /readyz",
	"GET /v1/signup-form",
	"GET /v1/signup-form/picture",
	"POST /v1/signup",
	"GET /v1/signup/confirm",
	"POST /v1/signup/confirm",
	"GET /v1/unsubscribe",
	"POST /v1/unsubscribe",
	"GET /v1/openapi.json",
	"GET /v1/webhooks/meta",
	"POST /v1/webhooks/meta",
	"POST /v1/payment/preview",
	"POST /v1/payment/checkout",
	"POST /v1/payment/finish",
	"POST /v1/webhooks/stripe",
	"POST /v1/webhooks/billing",
	"GET /v1/volunteer-shift",
	"POST /v1/volunteer-shift/signup",
	"GET /v1/volunteer-shift/confirm",
	"POST /v1/volunteer-shift/confirm",
	"GET /v1/petition",
	"POST /v1/petition/sign",
	"GET /v1/petition/confirm",
	"POST /v1/petition/confirm",
	"POST /v1/error-reports",
	"GET /v1/event",
	"POST /v1/event/rsvp",
	"GET /v1/event/confirm",
	"POST /v1/event/confirm",
	"POST /v1/sign-in/start",
	"POST /v1/sign-in/password",
	"POST /v1/sign-in/passkey",
	"POST /v1/sign-in/code",
	"POST /v1/sign-in/setup",
	"POST /v1/sign-in/setup/finish",
	"POST /v1/sign-in/request",
	"POST /v1/sign-in/sign-up",
	"POST /v1/sign-in/sign-up/code",
	"POST /v1/sign-in/sign-up/password",
	"POST /v1/sign-in/provider",
	"POST /v1/sign-in/provider/finish",
	"POST /v1/sign-in/provider/sign-up",
	"POST /v1/sign-in/provider/sign-up/code",
	"POST /v1/sign-in/forgot-password",
	"POST /v1/sign-in/reset-password/check",
	"POST /v1/sign-in/reset-password",
	"GET /v1/map-tiles/{z}/{x}/{y}",
}

// Authenticate requires a valid bearer access token on every request that
// is not to a public endpoint, and stores the authenticated user in the
// request context (auth.UserFromContext).
//
// The public endpoints are publicOperations plus alsoPublic, which is for
// routes that are not API operations: the documentation pages. Each entry
// is a method and a path, such as "GET /docs"; a segment in braces, such
// as {z}, matches any one segment.
//
// A missing or rejected token gets 401. The response never says which
// check failed; the reason is logged. If the identity provider's keys
// cannot be fetched the response is 503, so that clients retry instead of
// signing the user out.
//
// A token that starts like an API key (apikeys.IsKey) is checked by keys
// instead, when keys is not nil, and the key is stored too
// (auth.APIKeyFromContext). What a key may call is checked by
// TenantContext, once the operation is known.
func Authenticate(logger *slog.Logger, authenticator Authenticator, keys KeyAuthenticator, reporter errreport.Reporter, alsoPublic ...string) func(http.Handler) http.Handler {
	public := map[string]bool{}
	var templates [][]string
	for _, endpoint := range append(slices.Clone(publicOperations), alsoPublic...) {
		if strings.Contains(endpoint, "{") {
			templates = append(templates, strings.Split(endpoint, "/"))
			continue
		}
		public[endpoint] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if endpoint := r.Method + " " + r.URL.Path; public[endpoint] || matchesTemplate(templates, endpoint) {
				next.ServeHTTP(w, r)
				return
			}

			token, ok := bearerToken(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", "Bearer")
				WriteError(w, r, http.StatusUnauthorized, apierror.Unauthenticated, "Authentication is required.")
				return
			}

			var (
				user auth.User
				ctx  = r.Context()
				err  error
			)
			if keys != nil && apikeys.IsKey(token) {
				var key auth.APIKey
				user, key, err = keys.Authenticate(ctx, token)
				ctx = auth.ContextWithAPIKey(ctx, key)
			} else {
				user, err = authenticator.Authenticate(ctx, token)
			}
			requestID := slog.String("request_id", RequestIDFromContext(r.Context()))
			switch {
			case err == nil:
				next.ServeHTTP(w, r.WithContext(auth.ContextWithUser(ctx, user)))

			case errors.Is(err, auth.ErrInvalidToken):
				// The reason names the failed check. It contains neither
				// the token nor any of its claims.
				logger.InfoContext(r.Context(), "token rejected", requestID, slog.String("reason", err.Error()))
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				WriteError(w, r, http.StatusUnauthorized, apierror.Unauthenticated, "Authentication is required.")

			case errors.Is(err, auth.ErrAccountDisabled):
				// The token is genuine, so telling its holder why it is
				// refused reveals nothing to anyone else. Signing in again
				// will not help, hence no challenge that invites it.
				logger.InfoContext(r.Context(), "token rejected", requestID, slog.String("reason", err.Error()))
				w.Header().Set("WWW-Authenticate", "Bearer")
				WriteError(w, r, http.StatusUnauthorized, apierror.AccountDisabled, "The account is disabled.")

			case errors.Is(err, auth.ErrMFARequired):
				// The token is genuine; the sign-in behind it was not
				// strong enough. The challenge follows RFC 9470.
				logger.InfoContext(r.Context(), "token rejected", requestID, slog.String("reason", err.Error()))
				w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication"`)
				WriteError(w, r, http.StatusUnauthorized, apierror.MFARequired, "Multi-factor authentication is required.")

			case errors.Is(err, auth.ErrSessionEnded):
				// The token is genuine; its sign-in was ended by a password
				// reset. Signing in again helps.
				logger.InfoContext(r.Context(), "token rejected", requestID, slog.String("reason", err.Error()))
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				WriteError(w, r, http.StatusUnauthorized, apierror.SessionEnded, "The sign-in has been ended. Sign in again.")

			case errors.Is(err, auth.ErrUnavailable):
				logger.WarnContext(r.Context(), "identity provider keys unavailable", requestID)
				w.Header().Set("Retry-After", "5")
				WriteError(w, r, http.StatusServiceUnavailable, apierror.ServiceUnavailable, "Authentication is temporarily unavailable.")

			default:
				logger.ErrorContext(r.Context(), "authentication failed", requestID, slog.Any("error", err))
				reportError(reporter, r, err)
				WriteError(w, r, http.StatusInternalServerError, apierror.InternalError, "An unexpected error occurred.")
			}
		})
	}
}

// bearerToken extracts the token from "Authorization: Bearer <token>". The
// scheme is case-insensitive (RFC 9110).
func bearerToken(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, token, found := strings.Cut(values[0], " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

// matchesTemplate says whether endpoint ("GET /v1/...") matches one of the
// templates, split at slashes, where a segment in braces matches any one
// segment that is not empty.
func matchesTemplate(templates [][]string, endpoint string) bool {
	parts := strings.Split(endpoint, "/")
	for _, t := range templates {
		if len(t) != len(parts) {
			continue
		}
		match := true
		for i, seg := range t {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				if parts[i] == "" {
					match = false
					break
				}
				continue
			}
			if seg != parts[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
