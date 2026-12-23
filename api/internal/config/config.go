// Package config loads service configuration from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
)

// Config holds the runtime configuration of the API server.
type Config struct {
	// DatabaseURL is the PostgreSQL URL the API connects with, as the
	// writ_app role (DATABASE_URL, required). It contains a password and
	// must never be logged.
	DatabaseURL string
	// OIDCIssuer is the identity provider's issuer URL, which every access
	// token must name exactly in its iss claim (OIDC_ISSUER, required).
	OIDCIssuer string
	// OIDCAudience must be among each access token's aud values. With
	// Zitadel it is the project ID or the application's client ID
	// (OIDC_AUDIENCE, required).
	OIDCAudience string
	// OIDCJWKSURL is where the issuer publishes its signing keys
	// (OIDC_JWKS_URL, default <issuer>/oauth/v2/keys, Zitadel's path).
	OIDCJWKSURL string
	// OIDCRequireMFA rejects access tokens that were not obtained with
	// multi-factor authentication (OIDC_REQUIRE_MFA, default false).
	OIDCRequireMFA bool
	// OIDCMFAClaim is the token claim that lists how the user
	// authenticated (OIDC_MFA_CLAIM, default "amr").
	OIDCMFAClaim string
	// OIDCMFAMethods are the values of that claim that count as
	// multi-factor; a token needs at least one (OIDC_MFA_METHODS,
	// comma-separated, required when OIDC_REQUIRE_MFA is true). There is
	// no default on purpose: the values a provider issues must be read
	// from one of its real tokens, not assumed.
	OIDCMFAMethods []string
	// OIDCIntrospectionClientID and OIDCIntrospectionClientSecret are a
	// Zitadel API application's in the Writ project
	// (OIDC_INTROSPECTION_CLIENT_ID and OIDC_INTROSPECTION_CLIENT_SECRET,
	// both or neither). With them the API asks Zitadel about each access
	// token (decision 0069, "Signing out everywhere"): whether it is still
	// valid, when its sign-in started, which a password reset compares
	// with, and how, which OIDC_REQUIRE_MFA then reads. Without them a
	// password reset cannot end other logins.
	OIDCIntrospectionClientID     string
	OIDCIntrospectionClientSecret string
	// OIDCIntrospectionURL is the introspection endpoint
	// (OIDC_INTROSPECTION_URL, default <issuer>/oauth/v2/introspect,
	// Zitadel's path).
	OIDCIntrospectionURL string
	// TenantSelfServe lets any signed-in user create a tenant. When false,
	// only platform administrators may (TENANT_SELF_SERVE, default false).
	TenantSelfServe bool
	// TenantTrials starts every new tenant but a campaign on the 14-day
	// free trial (decision 0064). When false, new tenants are comped, as
	// they must be until Writ has billing (TENANT_TRIALS, default false).
	TenantTrials bool
	// Environment names where the API is running: local, staging or
	// production (ENVIRONMENT, default production, the strictest).
	Environment string
	// Port is the TCP port the HTTP server listens on (PORT, default 8080).
	Port int
	// LogLevel is the minimum level that is logged (LOG_LEVEL, default info).
	LogLevel slog.Level
	// ShutdownTimeout bounds how long in-flight requests may take to finish
	// after a shutdown signal (SHUTDOWN_TIMEOUT, default 15s).
	ShutdownTimeout time.Duration
	// RedisURL is where request counts for rate limiting are kept
	// (REDIS_URL, such as redis://localhost:6379/0). Empty turns rate
	// limiting off. It may hold a password: never log it.
	RedisURL string
	// TrustedProxyHops is how many proxies in front of the API append to
	// X-Forwarded-For (TRUSTED_PROXY_HOPS, default 0). Behind one load
	// balancer it is 1: the caller's address is the last one it added.
	// With 0 the connection's own address is used.
	TrustedProxyHops int
	// MailFrom is the address Writ sends email from (MAIL_FROM, such as
	// mail@example.org). Empty turns sending off: mailings can be written
	// but not sent.
	MailFrom string
	// MailTrackClicks says whether the worker counts clicks on mailings'
	// links (MAIL_TRACK_CLICKS, true or false, default false; decision
	// 0044). The API only reports it, so the web app can say how a
	// subject test's winner is chosen (decision 0061). The API and the
	// worker must be given the same value; Terraform passes both.
	MailTrackClicks bool
	// WebOrigin is the web app's origin (WEB_URL, such as
	// https://app.example.org), the one site whose pages may call the
	// public signup and unsubscribe operations from the browser. Empty
	// allows none.
	WebOrigin string
	// MetaAppSecret is the Meta app's secret (META_APP_SECRET), which
	// signs the webhooks Meta sends, and MetaVerifyToken is what Meta's
	// dashboard was told when the webhook was set up (META_VERIFY_TOKEN, at
	// least 16 characters). Both or neither; without them the webhook is
	// refused. Secrets: never log them.
	MetaAppSecret   string
	MetaVerifyToken string
	// MetaAppID is the Meta app's id (META_APP_ID), which turns on the
	// Graph API client (decision 0029): connecting accounts exchanges
	// Facebook Login's code with it. It must be the same app id as the
	// web app's META_APP_ID, whose login dialog made the code. It needs
	// META_APP_SECRET, META_VERIFY_TOKEN and SOCIAL_TOKEN_KEY, and cannot
	// be set with SOCIAL_DIR.
	MetaAppID string
	// MetaGraphVersion is the Graph API version called, such as v27.0
	// (META_GRAPH_VERSION; empty is the social module's default).
	MetaGraphVersion string
	// PaymentsTokenKey turns on workspaces' payments through their own
	// Helcim accounts (PAYMENTS_TOKEN_KEY, 32 bytes in base64, decision
	// 0088): it seals their API tokens and signs payment links, and needs
	// WEB_URL, where the links go. PaymentsDir (PAYMENTS_DIR) puts the
	// stand-in in Helcim's place, for development. The key is a secret:
	// never log it.
	PaymentsTokenKey []byte
	PaymentsDir      string
	// BillingHelcimToken turns on paying for Writ through Helcim on
	// Writ's own account (BILLING_HELCIM_TOKEN, decision 0087), and
	// BillingDir the stand-in for it (BILLING_DIR), for development: set
	// one, not both. Either needs BillingPlans (BILLING_PLANS:
	// plan=Helcim payment plan id, comma-separated, for monthly and
	// yearly). BillingWebhookVerifier (BILLING_WEBHOOK_VERIFIER, base64)
	// checks Helcim's webhook; without it the hourly check alone keeps
	// workspaces right. Secrets: never log them.
	BillingHelcimToken     string
	BillingWebhookVerifier string
	BillingDir             string
	BillingPlans           billing.Plans
	// AssistModel is "bedrock" to give the AI assistants Claude on Amazon
	// Bedrock through its Canada profiles (ASSIST_MODEL, decision 0094),
	// with credentials from the AWS chain, or "bedrock-nova" for Amazon
	// Nova Lite, locally only (decision 0100); AssistDir puts the stand-in
	// model in its place for development (ASSIST_DIR), writing each call
	// to a file there. Set one, not both; neither leaves the assistants
	// off. AssistMonthlyTokens is each workspace's allowance a month
	// (ASSIST_MONTHLY_TOKENS; assist.DefaultMonthlyTokens without it).
	AssistModel         string
	AssistDir           string
	AssistMonthlyTokens int64
	// SocialDir is where the stand-in for Meta writes replies (SOCIAL_DIR,
	// decision 0024), for development: it connects made-up accounts and
	// takes replies. Empty, and without MetaAppID, both are off. It needs
	// SocialTokenKey.
	SocialDir string
	// SocialTokenKey seals the Pages' access tokens in the database
	// (SOCIAL_TOKEN_KEY: 32 random bytes in base64). The worker needs the
	// same key. Secret: never log it.
	SocialTokenKey []byte
	// ErasureKey keys the fingerprints of erased people's addresses and
	// numbers (ERASURE_KEY, required: at least 32 random bytes in base64;
	// decision 0021). The worker and `purge erase` need the same key, and
	// it must never change without the rotation in decision 0021. It is
	// never stored in the database. Secret: never log it.
	ErasureKey []byte
	// WebhookSecretKey seals webhook endpoints' signing secrets
	// (WEBHOOK_SECRET_KEY: 32 random bytes in base64; decision 0059).
	// Without it, endpoints cannot be added. The worker needs the same
	// key. Secret: never log it.
	WebhookSecretKey []byte
	// MailboxSecretKey seals the passwords of team members' own
	// mailboxes (MAILBOX_SECRET_KEY: 32 random bytes in base64; decision
	// 0086). Without it, mailboxes cannot be connected and invitations go
	// from Writ's address. The worker needs the same key. Secret: never
	// log it.
	MailboxSecretKey []byte
	// SignInZitadelToken turns on Writ's own sign-in pages (decision
	// 0069): a token of a Zitadel machine user with the IAM_LOGIN_CLIENT
	// role, with which the API checks passwords, codes and passkeys
	// through Zitadel's Session API at OIDC_ISSUER (SIGNIN_ZITADEL_TOKEN).
	// It needs SignInStateKey, SignInClientKey and WEB_URL. Secret: never
	// log it.
	SignInZitadelToken string
	// SignInStateKey seals the state the web app carries between sign-in
	// steps (SIGNIN_STATE_KEY: 32 random bytes in base64). Secret.
	SignInStateKey []byte
	// SignInClientKey is the secret the web app's server sends as
	// Writ-Sign-In-Key (SIGNIN_CLIENT_KEY, at least 32 characters; the
	// web app is given the same value). Secret.
	SignInClientKey string
	// SignInPasskeyDomain is the WebAuthn relying party for passkeys and
	// security keys (SIGNIN_PASSKEY_DOMAIN; default WEB_URL's host name).
	// Passkeys made for one domain work only there, so it is chosen once
	// per environment.
	SignInPasskeyDomain string

	// ErrorReportKey is the secret the web app's server sends as
	// Writ-Error-Report-Key to report its errors (ERROR_REPORT_KEY, at
	// least 32 characters; the web app is given the same value; decision
	// 0080). Without it the web app's errors are not kept. Secret.
	ErrorReportKey string
}

// Values of Config.Environment.
const (
	EnvLocal      = "local"
	EnvStaging    = "staging"
	EnvProduction = "production"
)

// DocsEnabled reports whether the interactive API documentation is served.
// It never is in production.
func (c Config) DocsEnabled() bool {
	return c.Environment != EnvProduction
}

// Addr returns the listen address for the HTTP server.
func (c Config) Addr() string {
	return ":" + strconv.Itoa(c.Port)
}

// Load reads the configuration using getenv, which has the signature of
// os.Getenv. Unset or empty variables fall back to their defaults. All
// invalid values are reported together.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Environment:     EnvProduction,
		OIDCMFAClaim:    auth.DefaultAuthMethodsClaim,
		Port:            8080,
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 15 * time.Second,
	}
	var errs []error

	cfg.DatabaseURL = strings.TrimSpace(getenv("DATABASE_URL"))
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL: is required"))
	}

	cfg.OIDCIssuer = strings.TrimSpace(getenv("OIDC_ISSUER"))
	if err := auth.CheckProviderURL(cfg.OIDCIssuer); err != nil {
		errs = append(errs, fmt.Errorf("OIDC_ISSUER: %w", err))
	}
	cfg.OIDCAudience = strings.TrimSpace(getenv("OIDC_AUDIENCE"))
	if cfg.OIDCAudience == "" {
		errs = append(errs, errors.New("OIDC_AUDIENCE: is required"))
	}
	cfg.OIDCJWKSURL = strings.TrimSpace(getenv("OIDC_JWKS_URL"))
	if cfg.OIDCJWKSURL == "" {
		cfg.OIDCJWKSURL = strings.TrimRight(cfg.OIDCIssuer, "/") + "/oauth/v2/keys"
	} else if err := auth.CheckProviderURL(cfg.OIDCJWKSURL); err != nil {
		errs = append(errs, fmt.Errorf("OIDC_JWKS_URL: %w", err))
	}

	if v := strings.TrimSpace(getenv("OIDC_REQUIRE_MFA")); v != "" {
		require, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("OIDC_REQUIRE_MFA: %q is not true or false", v))
		}
		cfg.OIDCRequireMFA = require
	}
	if v := strings.TrimSpace(getenv("OIDC_MFA_CLAIM")); v != "" {
		cfg.OIDCMFAClaim = v
	}
	for _, method := range strings.Split(getenv("OIDC_MFA_METHODS"), ",") {
		if method = strings.TrimSpace(method); method != "" {
			cfg.OIDCMFAMethods = append(cfg.OIDCMFAMethods, method)
		}
	}
	cfg.OIDCIntrospectionClientID = strings.TrimSpace(getenv("OIDC_INTROSPECTION_CLIENT_ID"))
	cfg.OIDCIntrospectionClientSecret = strings.TrimSpace(getenv("OIDC_INTROSPECTION_CLIENT_SECRET"))
	if (cfg.OIDCIntrospectionClientID == "") != (cfg.OIDCIntrospectionClientSecret == "") {
		errs = append(errs, errors.New("OIDC_INTROSPECTION_CLIENT_ID and OIDC_INTROSPECTION_CLIENT_SECRET: set both or neither"))
	}
	cfg.OIDCIntrospectionURL = strings.TrimSpace(getenv("OIDC_INTROSPECTION_URL"))
	if cfg.OIDCIntrospectionURL == "" {
		cfg.OIDCIntrospectionURL = strings.TrimRight(cfg.OIDCIssuer, "/") + "/oauth/v2/introspect"
	} else if err := auth.CheckProviderURL(cfg.OIDCIntrospectionURL); err != nil {
		errs = append(errs, fmt.Errorf("OIDC_INTROSPECTION_URL: %w", err))
	}
	if cfg.OIDCRequireMFA && len(cfg.OIDCMFAMethods) == 0 {
		errs = append(errs, errors.New("OIDC_MFA_METHODS: is required when OIDC_REQUIRE_MFA is true"))
	}

	if v := strings.TrimSpace(getenv("TENANT_SELF_SERVE")); v != "" {
		selfServe, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("TENANT_SELF_SERVE: %q is not true or false", v))
		}
		cfg.TenantSelfServe = selfServe
	}
	if v := strings.TrimSpace(getenv("TENANT_TRIALS")); v != "" {
		trials, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("TENANT_TRIALS: %q is not true or false", v))
		}
		cfg.TenantTrials = trials
	}

	if v := strings.TrimSpace(getenv("ENVIRONMENT")); v != "" {
		if !slices.Contains([]string{EnvLocal, EnvStaging, EnvProduction}, v) {
			errs = append(errs, fmt.Errorf("ENVIRONMENT: %q is not one of local, staging, production", v))
		}
		cfg.Environment = v
	}

	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, fmt.Errorf("PORT: %q is not a port number between 1 and 65535", v))
		} else {
			cfg.Port = port
		}
	}

	if v := strings.TrimSpace(getenv("LOG_LEVEL")); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL: %q is not one of debug, info, warn, error", v))
		}
	}

	if v := strings.TrimSpace(getenv("SHUTDOWN_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT: %q is not a positive duration such as 15s", v))
		} else {
			cfg.ShutdownTimeout = d
		}
	}

	cfg.RedisURL = strings.TrimSpace(getenv("REDIS_URL"))
	if cfg.RedisURL != "" && !strings.HasPrefix(cfg.RedisURL, "redis://") && !strings.HasPrefix(cfg.RedisURL, "rediss://") {
		// The value may hold a password, so it is not repeated.
		errs = append(errs, errors.New("REDIS_URL: must start with redis:// or rediss://"))
	}

	if v := strings.TrimSpace(getenv("TRUSTED_PROXY_HOPS")); v != "" {
		hops, err := strconv.Atoi(v)
		if err != nil || hops < 0 || hops > 5 {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXY_HOPS: %q is not a whole number from 0 to 5", v))
		} else {
			cfg.TrustedProxyHops = hops
		}
	}

	cfg.MailFrom = strings.TrimSpace(getenv("MAIL_FROM"))
	if cfg.MailFrom != "" {
		if a, err := mail.ParseAddress(cfg.MailFrom); err != nil || a.Address != cfg.MailFrom {
			errs = append(errs, fmt.Errorf("MAIL_FROM: %q is not a bare email address", cfg.MailFrom))
		}
	}
	if v := strings.TrimSpace(getenv("MAIL_TRACK_CLICKS")); v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("MAIL_TRACK_CLICKS: %q is not true or false", v))
		}
		cfg.MailTrackClicks = on
	}

	if v := strings.TrimSpace(getenv("WEB_URL")); v != "" {
		origin, err := webOrigin(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("WEB_URL: %w", err))
		}
		cfg.WebOrigin = origin
	}

	cfg.MetaAppSecret = strings.TrimSpace(getenv("META_APP_SECRET"))
	cfg.MetaVerifyToken = strings.TrimSpace(getenv("META_VERIFY_TOKEN"))
	switch {
	case (cfg.MetaAppSecret == "") != (cfg.MetaVerifyToken == ""):
		errs = append(errs, errors.New("META_APP_SECRET and META_VERIFY_TOKEN: set both or neither"))
	case cfg.MetaVerifyToken != "" && len(cfg.MetaVerifyToken) < 16:
		errs = append(errs, errors.New("META_VERIFY_TOKEN: must be at least 16 characters"))
	}

	cfg.AssistModel = strings.TrimSpace(getenv("ASSIST_MODEL"))
	cfg.AssistDir = strings.TrimSpace(getenv("ASSIST_DIR"))
	switch {
	case cfg.AssistModel == "bedrock-nova" && cfg.Environment != "local":
		errs = append(errs, errors.New("ASSIST_MODEL: bedrock-nova is for trying the assistants out on a developer's machine (ENVIRONMENT=local)"))
	case cfg.AssistModel != "" && cfg.AssistModel != "bedrock" && cfg.AssistModel != "bedrock-nova":
		errs = append(errs, fmt.Errorf("ASSIST_MODEL: %q is not a model Writ knows (bedrock, or bedrock-nova locally)", cfg.AssistModel))
	case cfg.AssistModel != "" && cfg.AssistDir != "":
		errs = append(errs, errors.New("ASSIST_MODEL and ASSIST_DIR: set one, not both (Bedrock or the stand-in)"))
	}
	cfg.AssistMonthlyTokens = defaultAssistMonthlyTokens
	if v := strings.TrimSpace(getenv("ASSIST_MONTHLY_TOKENS")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			errs = append(errs, errors.New("ASSIST_MONTHLY_TOKENS: must be a whole number of tokens, 1 or more"))
		}
		cfg.AssistMonthlyTokens = n
	}

	cfg.SocialDir = strings.TrimSpace(getenv("SOCIAL_DIR"))
	if v := strings.TrimSpace(getenv("SOCIAL_TOKEN_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			errs = append(errs, errors.New("SOCIAL_TOKEN_KEY: must be 32 bytes in base64 (openssl rand -base64 32)"))
		}
		cfg.SocialTokenKey = key
	}
	if cfg.SocialDir != "" && cfg.SocialTokenKey == nil {
		errs = append(errs, errors.New("SOCIAL_TOKEN_KEY: is required with SOCIAL_DIR"))
	}

	errs = append(errs, loadSignIn(&cfg, getenv)...)

	if v := strings.TrimSpace(getenv("WEBHOOK_SECRET_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			errs = append(errs, errors.New("WEBHOOK_SECRET_KEY: must be 32 bytes in base64 (openssl rand -base64 32)"))
		}
		cfg.WebhookSecretKey = key
	}

	if v := strings.TrimSpace(getenv("MAILBOX_SECRET_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			errs = append(errs, errors.New("MAILBOX_SECRET_KEY: must be 32 bytes in base64 (openssl rand -base64 32)"))
		}
		cfg.MailboxSecretKey = key
	}

	// Imports and restores check every row and record against the erased
	// people, so the API does not start without the key.
	if v := strings.TrimSpace(getenv("ERASURE_KEY")); v == "" {
		errs = append(errs, errors.New("ERASURE_KEY: is required (at least 32 random bytes in base64: openssl rand -base64 32)"))
	} else if key, err := base64.StdEncoding.DecodeString(v); err != nil || len(key) < minErasureKeyBytes {
		errs = append(errs, fmt.Errorf("ERASURE_KEY: must be at least %d random bytes in base64 (openssl rand -base64 32)", minErasureKeyBytes))
	} else {
		cfg.ErasureKey = key
	}

	cfg.MetaAppID = strings.TrimSpace(getenv("META_APP_ID"))
	if cfg.MetaAppID != "" {
		if !metaAppIDShape.MatchString(cfg.MetaAppID) {
			errs = append(errs, fmt.Errorf("META_APP_ID: %q is not a Meta app id (a number)", cfg.MetaAppID))
		}
		if cfg.SocialDir != "" {
			errs = append(errs, errors.New("META_APP_ID and SOCIAL_DIR: set one, not both (the real Meta app or the stand-in)"))
		}
		if cfg.MetaAppSecret == "" || cfg.MetaVerifyToken == "" {
			errs = append(errs, errors.New("META_APP_SECRET and META_VERIFY_TOKEN: are required with META_APP_ID"))
		}
		if cfg.SocialTokenKey == nil {
			errs = append(errs, errors.New("SOCIAL_TOKEN_KEY: is required with META_APP_ID"))
		}
	}
	// Stripe is gone (decision 0090): a setting left behind is named, so
	// it is taken out rather than thought to do something.
	for _, name := range []string{"STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET"} {
		if strings.TrimSpace(getenv(name)) != "" {
			errs = append(errs, fmt.Errorf("%s: is no longer read; workspaces connect their own Helcim accounts (PAYMENTS_TOKEN_KEY, decision 0090)", name))
		}
	}
	cfg.PaymentsDir = strings.TrimSpace(getenv("PAYMENTS_DIR"))
	if v := strings.TrimSpace(getenv("PAYMENTS_TOKEN_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			errs = append(errs, errors.New("PAYMENTS_TOKEN_KEY: must be 32 bytes in base64 (openssl rand -base64 32)"))
		} else {
			cfg.PaymentsTokenKey = key
		}
		if cfg.WebOrigin == "" {
			errs = append(errs, errors.New("WEB_URL: is required with PAYMENTS_TOKEN_KEY (payment links go to it)"))
		}
	} else if cfg.PaymentsDir != "" {
		errs = append(errs, errors.New("PAYMENTS_DIR: needs PAYMENTS_TOKEN_KEY"))
	}

	errs = append(errs, loadBilling(&cfg, getenv)...)

	cfg.MetaGraphVersion = strings.TrimSpace(getenv("META_GRAPH_VERSION"))
	if cfg.MetaGraphVersion != "" && !graphVersionShape.MatchString(cfg.MetaGraphVersion) {
		errs = append(errs, fmt.Errorf("META_GRAPH_VERSION: %q is not a Graph API version such as v27.0", cfg.MetaGraphVersion))
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// loadBilling reads the settings for paying for Writ (decision 0087).
func loadBilling(cfg *Config, getenv func(string) string) []error {
	var errs []error
	cfg.BillingHelcimToken = strings.TrimSpace(getenv("BILLING_HELCIM_TOKEN"))
	cfg.BillingWebhookVerifier = strings.TrimSpace(getenv("BILLING_WEBHOOK_VERIFIER"))
	cfg.BillingDir = strings.TrimSpace(getenv("BILLING_DIR"))
	switch {
	case cfg.BillingHelcimToken != "" && cfg.BillingDir != "":
		errs = append(errs, errors.New("BILLING_HELCIM_TOKEN and BILLING_DIR: set one, not both (Helcim or the stand-in)"))
	case cfg.BillingHelcimToken != "" && (len(cfg.BillingHelcimToken) < 16 || strings.ContainsAny(cfg.BillingHelcimToken, " \t\r\n")):
		errs = append(errs, errors.New("BILLING_HELCIM_TOKEN: is not a Helcim API token"))
	}
	plans := strings.TrimSpace(getenv("BILLING_PLANS"))
	var err error
	if cfg.BillingPlans, err = billing.ParsePlans(plans); err != nil {
		errs = append(errs, err)
	}
	on := cfg.BillingHelcimToken != "" || cfg.BillingDir != ""
	switch {
	case on && plans == "":
		errs = append(errs, errors.New("BILLING_PLANS: is required with BILLING_HELCIM_TOKEN or BILLING_DIR"))
	case !on && plans != "":
		errs = append(errs, errors.New("BILLING_PLANS: needs BILLING_HELCIM_TOKEN or BILLING_DIR"))
	}
	switch {
	case cfg.BillingWebhookVerifier == "":
	case !on:
		errs = append(errs, errors.New("BILLING_WEBHOOK_VERIFIER: needs BILLING_HELCIM_TOKEN or BILLING_DIR"))
	case len(billing.VerifierKey(cfg.BillingWebhookVerifier)) < 16:
		errs = append(errs, errors.New("BILLING_WEBHOOK_VERIFIER: is not Helcim's verifier token (base64, 16 bytes or more)"))
	}
	return errs
}

// loadSignIn reads the settings of Writ's own sign-in (decision 0069),
// after WEB_URL.
func loadSignIn(cfg *Config, getenv func(string) string) []error {
	var errs []error
	cfg.SignInZitadelToken = strings.TrimSpace(getenv("SIGNIN_ZITADEL_TOKEN"))
	cfg.SignInClientKey = strings.TrimSpace(getenv("SIGNIN_CLIENT_KEY"))
	cfg.ErrorReportKey = strings.TrimSpace(getenv("ERROR_REPORT_KEY"))
	if cfg.ErrorReportKey != "" && len(cfg.ErrorReportKey) < 32 {
		errs = append(errs, errors.New("ERROR_REPORT_KEY: must be at least 32 characters (openssl rand -base64 32)"))
	}
	cfg.SignInPasskeyDomain = strings.ToLower(strings.TrimSpace(getenv("SIGNIN_PASSKEY_DOMAIN")))
	stateKey := strings.TrimSpace(getenv("SIGNIN_STATE_KEY"))
	if stateKey != "" {
		key, err := base64.StdEncoding.DecodeString(stateKey)
		if err != nil || len(key) != 32 {
			errs = append(errs, errors.New("SIGNIN_STATE_KEY: must be 32 bytes in base64 (openssl rand -base64 32)"))
		}
		cfg.SignInStateKey = key
	}
	if cfg.SignInClientKey != "" && len(cfg.SignInClientKey) < 32 {
		errs = append(errs, errors.New("SIGNIN_CLIENT_KEY: must be at least 32 characters (openssl rand -base64 32)"))
	}
	if cfg.SignInPasskeyDomain != "" && !passkeyDomainShape.MatchString(cfg.SignInPasskeyDomain) {
		errs = append(errs, errors.New("SIGNIN_PASSKEY_DOMAIN: must be a host name, such as app.example.org"))
	}
	if cfg.SignInZitadelToken == "" {
		if stateKey != "" || cfg.SignInClientKey != "" || cfg.SignInPasskeyDomain != "" {
			errs = append(errs, errors.New("SIGNIN_ZITADEL_TOKEN: is required with SIGNIN_STATE_KEY, SIGNIN_CLIENT_KEY or SIGNIN_PASSKEY_DOMAIN"))
		}
		return errs
	}
	if stateKey == "" {
		errs = append(errs, errors.New("SIGNIN_STATE_KEY: is required with SIGNIN_ZITADEL_TOKEN"))
	}
	if cfg.SignInClientKey == "" {
		errs = append(errs, errors.New("SIGNIN_CLIENT_KEY: is required with SIGNIN_ZITADEL_TOKEN"))
	}
	if cfg.WebOrigin == "" {
		errs = append(errs, errors.New("WEB_URL: is required with SIGNIN_ZITADEL_TOKEN (sign-ins finish at its callback)"))
	} else if cfg.SignInPasskeyDomain == "" {
		if u, err := url.Parse(cfg.WebOrigin); err == nil {
			cfg.SignInPasskeyDomain = u.Hostname()
		}
	}
	return errs
}

// minErasureKeyBytes is contacts.MinErasureKeyBytes, the shortest key
// accepted.
const minErasureKeyBytes = 32

// defaultAssistMonthlyTokens is assist.DefaultMonthlyTokens, which config
// cannot import.
const defaultAssistMonthlyTokens = 20_000_000

var (
	metaAppIDShape = regexp.MustCompile(`^[0-9]{5,20}$`)
	// passkeyDomainShape is a host name: WebAuthn's relying party id.
	passkeyDomainShape = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	graphVersionShape  = regexp.MustCompile(`^v[1-9][0-9]?\.[0-9]$`)
)

// webOrigin returns the origin of the web app's address: a scheme and a
// host, with nothing after it.
func webOrigin(v string) (string, error) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q is not a web address with nothing after the host, such as https://app.example.org", v)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// AssistConfigured says whether this server has an AI model for the
// assistants: Bedrock or the stand-in.
func (c Config) AssistConfigured() bool {
	return c.AssistModel != "" || c.AssistDir != ""
}

// ClicksCounted says whether clicks on mailings' links are counted: the
// worker counts them only when it sends email (MAIL_FROM) and
// MAIL_TRACK_CLICKS is true.
func (c Config) ClicksCounted() bool {
	return c.MailFrom != "" && c.MailTrackClicks
}
