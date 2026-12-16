package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Token introspection (RFC 7662) tells the API what an access token does
// not carry: whether the identity provider still holds it valid, when the
// sign-in behind it started (auth_time) and how (amr). Zitadel's access
// tokens have neither claim, and a refreshed token reports the first
// sign-in's, so the API can refuse every login that started before a
// password reset and check the second factor itself (decision 0069,
// "Signing out everywhere"; checked on the local Zitadel v4.21.0).

const (
	introspectionTimeout = 5 * time.Second
	// An answer is reused for this long (never past the token's expiry),
	// so that a token Zitadel stops holding valid, for a deactivated or
	// deleted user, is refused within minutes.
	introspectionCacheFor = 5 * time.Minute
	// At most this many answers are kept; past it, the cache starts over.
	introspectionCacheSize = 20000
	maxIntrospectionBytes  = 64 << 10
)

// IntrospectionConfig configures an Introspector.
type IntrospectionConfig struct {
	// URL is the provider's introspection endpoint.
	URL string
	// ClientID and ClientSecret are an API application's, sent with HTTP
	// Basic authentication. Zitadel answers only for tokens whose audience
	// includes that application's project.
	ClientID     string
	ClientSecret string
	// HTTPClient defaults to a client with a timeout.
	HTTPClient *http.Client
	// Now is the clock. Defaults to time.Now.
	Now func() time.Time
}

// Introspector is a TokenVerifier that asks the identity provider about
// each token the inner verifier accepts, and adds what it says to Claims.
type Introspector struct {
	inner  TokenVerifier
	cfg    IntrospectionConfig
	flight singleflight.Group

	mu    sync.Mutex
	cache map[[sha256.Size]byte]introspected
}

type introspected struct {
	err       error // nil, or wrapping ErrInvalidToken
	subject   string
	authTime  time.Time
	methods   []string
	keepUntil time.Time
}

// NewIntrospector returns an Introspector around inner.
func NewIntrospector(inner TokenVerifier, cfg IntrospectionConfig) *Introspector {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: introspectionTimeout}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Introspector{inner: inner, cfg: cfg, cache: map[[sha256.Size]byte]introspected{}}
}

// Verify verifies the token with the inner verifier, then asks the
// provider about it. A token the provider says is not active, or that is
// another subject's, or that has no sign-in time, is ErrInvalidToken; a
// provider that cannot be asked is ErrUnavailable.
func (i *Introspector) Verify(ctx context.Context, raw string) (Claims, error) {
	claims, err := i.inner.Verify(ctx, raw)
	if err != nil {
		return Claims{}, err
	}
	key := sha256.Sum256([]byte(raw))
	answer, ok := i.cached(key)
	if !ok {
		v, err, _ := i.flight.Do(string(key[:]), func() (any, error) {
			a, err := i.ask(ctx, raw)
			if err != nil {
				return introspected{}, err
			}
			i.keep(key, a)
			return a, nil
		})
		if err != nil {
			return Claims{}, err
		}
		answer = v.(introspected)
	}
	if answer.err != nil {
		return Claims{}, answer.err
	}
	if answer.subject != claims.Subject {
		return Claims{}, invalid("the identity provider names another subject")
	}
	claims.AuthTime = answer.authTime
	claims.AuthMethods = answer.methods
	return claims, nil
}

func (i *Introspector) cached(key [sha256.Size]byte) (introspected, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	a, ok := i.cache[key]
	if !ok || !i.cfg.Now().Before(a.keepUntil) {
		return introspected{}, false
	}
	return a, true
}

func (i *Introspector) keep(key [sha256.Size]byte, a introspected) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.cache) >= introspectionCacheSize {
		now := i.cfg.Now()
		for k, v := range i.cache {
			if !now.Before(v.keepUntil) {
				delete(i.cache, k)
			}
		}
		if len(i.cache) >= introspectionCacheSize {
			clear(i.cache)
		}
	}
	i.cache[key] = a
}

// ask calls the endpoint. The answer is not logged: it holds the user's
// profile.
func (i *Introspector) ask(ctx context.Context, raw string) (introspected, error) {
	form := url.Values{"token": {raw}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.cfg.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return introspected{}, fmt.Errorf("auth: building the introspection request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	// RFC 6749 section 2.3.1: both parts are form-encoded first.
	req.SetBasicAuth(url.QueryEscape(i.cfg.ClientID), url.QueryEscape(i.cfg.ClientSecret))

	resp, err := i.cfg.HTTPClient.Do(req)
	if err != nil {
		return introspected{}, fmt.Errorf("%w: calling introspection: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return introspected{}, fmt.Errorf("%w: introspection answered status %d", ErrUnavailable, resp.StatusCode)
	}
	var body struct {
		Active   bool            `json:"active"`
		Subject  string          `json:"sub"`
		AuthTime int64           `json:"auth_time"`
		Expiry   int64           `json:"exp"`
		Methods  json.RawMessage `json:"amr"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxIntrospectionBytes)).Decode(&body); err != nil {
		// The decode error could quote the response, which holds the
		// user's profile, so it is not wrapped.
		return introspected{}, fmt.Errorf("%w: the introspection response is not valid JSON", ErrUnavailable)
	}

	now := i.cfg.Now()
	keepUntil := now.Add(introspectionCacheFor)
	if body.Expiry > 0 && time.Unix(body.Expiry, 0).Before(keepUntil) {
		keepUntil = time.Unix(body.Expiry, 0)
	}
	a := introspected{keepUntil: keepUntil}
	switch {
	case !body.Active:
		a.err = invalid("the identity provider says the token is not active")
	case body.AuthTime <= 0:
		a.err = invalid("the identity provider gives no sign-in time")
	default:
		a.subject = body.Subject
		a.authTime = time.Unix(body.AuthTime, 0)
		a.methods = stringValues(body.Methods)
	}
	return a, nil
}
