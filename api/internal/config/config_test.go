package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

const testDatabaseURL = "postgres://writ_app@localhost:5432/writ"

const testErasureKey = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=" //nolint:gosec // fictional

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// required returns the variables that have no default, plus overrides.
func required(overrides map[string]string) func(string) string {
	m := map[string]string{
		"DATABASE_URL":  testDatabaseURL,
		"OIDC_ISSUER":   "https://auth.example.ca",
		"OIDC_AUDIENCE": "writ-api",
		// A fictional key: 32 bytes of 0x02.
		"ERASURE_KEY": testErasureKey,
	}
	for k, v := range overrides {
		m[k] = v
	}
	return env(m)
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DatabaseURL != testDatabaseURL || cfg.Port != 8080 || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.OIDCIssuer != "https://auth.example.ca" || cfg.OIDCAudience != "writ-api" ||
		cfg.OIDCJWKSURL != "https://auth.example.ca/oauth/v2/keys" {
		t.Errorf("unexpected identity provider settings: %+v", cfg)
	}
	if got := cfg.Addr(); got != ":8080" {
		t.Errorf("Addr() = %q, want %q", got, ":8080")
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(required(map[string]string{
		"PORT":               "9090",
		"LOG_LEVEL":          "debug",
		"SHUTDOWN_TIMEOUT":   "30s",
		"REDIS_URL":          "redis://localhost:6379/0",
		"TRUSTED_PROXY_HOPS": "1",
		"MAIL_FROM":          "mail@example.org",
		"MAIL_TRACK_CLICKS":  "true",
		"WEB_URL":            "https://App.example.org/",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != 9090 || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 30*time.Second ||
		cfg.RedisURL != "redis://localhost:6379/0" || cfg.TrustedProxyHops != 1 || cfg.MailFrom != "mail@example.org" ||
		!cfg.MailTrackClicks || cfg.WebOrigin != "https://app.example.org" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

func TestLoadReportsAllInvalidValues(t *testing.T) {
	_, err := Load(env(map[string]string{
		"PORT":               "70000",
		"LOG_LEVEL":          "loud",
		"SHUTDOWN_TIMEOUT":   "-1s",
		"REDIS_URL":          "http://:secret@localhost:6379",
		"TRUSTED_PROXY_HOPS": "-1",
		"MAIL_FROM":          "Writ <mail@example.org>",
		"MAIL_TRACK_CLICKS":  "sometimes",
		"WEB_URL":            "https://app.example.org/en",
	}))
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	for _, name := range []string{"DATABASE_URL", "OIDC_ISSUER", "OIDC_AUDIENCE", "PORT", "LOG_LEVEL", "SHUTDOWN_TIMEOUT",
		"REDIS_URL", "TRUSTED_PROXY_HOPS", "MAIL_FROM", "MAIL_TRACK_CLICKS", "WEB_URL", "ERASURE_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the error echoes the Redis password: %v", err)
	}
}

func TestLoadIdentityProviderURLs(t *testing.T) {
	tests := []struct {
		name, issuer, jwksURL string
		wantErr               string
		wantJWKSURL           string
	}{
		{name: "https", issuer: "https://auth.example.ca", wantJWKSURL: "https://auth.example.ca/oauth/v2/keys"},
		{name: "explicit key URL", issuer: "https://auth.example.ca", jwksURL: "https://keys.example.ca/jwks.json", wantJWKSURL: "https://keys.example.ca/jwks.json"},
		{name: "http on loopback for development", issuer: "http://localhost:8082", wantJWKSURL: "http://localhost:8082/oauth/v2/keys"},
		{name: "http on a loopback address", issuer: "http://127.0.0.1:8082", wantJWKSURL: "http://127.0.0.1:8082/oauth/v2/keys"},
		{name: "http elsewhere", issuer: "http://auth.example.ca", wantErr: "OIDC_ISSUER"},
		{name: "http host that only starts with localhost", issuer: "http://localhost.example.ca", wantErr: "OIDC_ISSUER"},
		{name: "not a URL", issuer: "auth.example.ca", wantErr: "OIDC_ISSUER"},
		{name: "credentials in the URL", issuer: "https://someone@auth.example.ca", wantErr: "OIDC_ISSUER"},
		{name: "http key URL", issuer: "https://auth.example.ca", jwksURL: "http://keys.example.ca/jwks.json", wantErr: "OIDC_JWKS_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(required(map[string]string{"OIDC_ISSUER": tt.issuer, "OIDC_JWKS_URL": tt.jwksURL}))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want one naming %s", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "someone") {
					t.Errorf("the error echoes the URL: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.OIDCJWKSURL != tt.wantJWKSURL {
				t.Errorf("OIDCJWKSURL = %q, want %q", cfg.OIDCJWKSURL, tt.wantJWKSURL)
			}
		})
	}
}

func TestLoadMFA(t *testing.T) {
	t.Run("off by default, with the standard claim", func(t *testing.T) {
		cfg, err := Load(required(nil))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.OIDCRequireMFA || cfg.OIDCMFAClaim != "amr" || len(cfg.OIDCMFAMethods) != 0 {
			t.Errorf("unexpected MFA defaults: %+v", cfg)
		}
	})

	t.Run("requiring MFA needs the accepted methods spelled out", func(t *testing.T) {
		_, err := Load(required(map[string]string{"OIDC_REQUIRE_MFA": "true"}))
		if err == nil || !strings.Contains(err.Error(), "OIDC_MFA_METHODS") {
			t.Errorf("Load() error = %v, want one naming OIDC_MFA_METHODS", err)
		}
	})

	t.Run("methods are a comma-separated list", func(t *testing.T) {
		cfg, err := Load(required(map[string]string{
			"OIDC_REQUIRE_MFA": "true", "OIDC_MFA_METHODS": " one, two ,,three ", "OIDC_MFA_CLAIM": "methods",
		}))
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.OIDCRequireMFA || cfg.OIDCMFAClaim != "methods" || strings.Join(cfg.OIDCMFAMethods, "|") != "one|two|three" {
			t.Errorf("unexpected MFA settings: %+v", cfg)
		}
	})

	t.Run("a value that is not a boolean is an error, not false", func(t *testing.T) {
		_, err := Load(required(map[string]string{"OIDC_REQUIRE_MFA": "yes please"}))
		if err == nil || !strings.Contains(err.Error(), "OIDC_REQUIRE_MFA") {
			t.Errorf("Load() error = %v, want one naming OIDC_REQUIRE_MFA", err)
		}
	})
}

func TestLoadIntrospection(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDCIntrospectionClientID != "" || !strings.HasSuffix(cfg.OIDCIntrospectionURL, "/oauth/v2/introspect") {
		t.Errorf("defaults: %+v", cfg)
	}
	for _, half := range []string{"OIDC_INTROSPECTION_CLIENT_ID", "OIDC_INTROSPECTION_CLIENT_SECRET"} {
		if _, err := Load(required(map[string]string{half: "x"})); err == nil || !strings.Contains(err.Error(), "both or neither") {
			t.Errorf("only %s: error = %v", half, err)
		}
	}
	cfg, err = Load(required(map[string]string{
		"OIDC_INTROSPECTION_CLIENT_ID": "id", "OIDC_INTROSPECTION_CLIENT_SECRET": "secret",
		"OIDC_INTROSPECTION_URL": "https://auth.example.test/introspect",
	}))
	if err != nil || cfg.OIDCIntrospectionClientID != "id" || cfg.OIDCIntrospectionURL != "https://auth.example.test/introspect" {
		t.Fatalf("set: %+v, %v", cfg, err)
	}
}

func TestLoadTenantSelfServe(t *testing.T) {
	for value, want := range map[string]bool{"": false, "false": false, "true": true, "1": true} {
		cfg, err := Load(required(map[string]string{"TENANT_SELF_SERVE": value}))
		if err != nil {
			t.Fatalf("TENANT_SELF_SERVE=%q: %v", value, err)
		}
		if cfg.TenantSelfServe != want {
			t.Errorf("TENANT_SELF_SERVE=%q: TenantSelfServe = %v, want %v", value, cfg.TenantSelfServe, want)
		}
	}
	// A typo must not quietly open tenant creation to everyone, nor
	// quietly leave it closed.
	if _, err := Load(required(map[string]string{"TENANT_SELF_SERVE": "yes please"})); err == nil || !strings.Contains(err.Error(), "TENANT_SELF_SERVE") {
		t.Errorf("Load() error = %v, want one naming TENANT_SELF_SERVE", err)
	}
}

func TestLoadTenantTrials(t *testing.T) {
	for value, want := range map[string]bool{"": false, "false": false, "true": true, "1": true} {
		cfg, err := Load(required(map[string]string{"TENANT_TRIALS": value}))
		if err != nil {
			t.Fatalf("TENANT_TRIALS=%q: %v", value, err)
		}
		if cfg.TenantTrials != want {
			t.Errorf("TENANT_TRIALS=%q: TenantTrials = %v, want %v", value, cfg.TenantTrials, want)
		}
	}
	// A typo must not quietly start or skip trials.
	if _, err := Load(required(map[string]string{"TENANT_TRIALS": "yes please"})); err == nil || !strings.Contains(err.Error(), "TENANT_TRIALS") {
		t.Errorf("Load() error = %v, want one naming TENANT_TRIALS", err)
	}
}

func TestLoadEnvironment(t *testing.T) {
	for env, wantDocs := range map[string]bool{"": false, "production": false, "staging": true, "local": true} {
		cfg, err := Load(required(map[string]string{"ENVIRONMENT": env}))
		if err != nil {
			t.Fatalf("ENVIRONMENT=%q: %v", env, err)
		}
		if cfg.DocsEnabled() != wantDocs {
			t.Errorf("ENVIRONMENT=%q: DocsEnabled() = %v, want %v", env, cfg.DocsEnabled(), wantDocs)
		}
	}
	if cfg, _ := Load(required(nil)); cfg.Environment != EnvProduction {
		t.Errorf("default environment = %q, want production", cfg.Environment)
	}
	if _, err := Load(required(map[string]string{"ENVIRONMENT": "prod"})); err == nil || !strings.Contains(err.Error(), "ENVIRONMENT") {
		t.Errorf("Load() error = %v, want one naming ENVIRONMENT", err)
	}
}

func TestLoadSocial(t *testing.T) {
	// A fictional key: 32 bytes of 0x01.
	const key = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	cfg, err := Load(required(map[string]string{ //nolint:gosec // fictional values
		"META_APP_SECRET":   "not-a-real-secret",
		"META_VERIFY_TOKEN": "a-verify-token-of-test",
		"SOCIAL_DIR":        "/tmp/social",
		"SOCIAL_TOKEN_KEY":  key,
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.MetaAppSecret != "not-a-real-secret" || cfg.MetaVerifyToken != "a-verify-token-of-test" ||
		cfg.SocialDir != "/tmp/social" || len(cfg.SocialTokenKey) != 32 {
		t.Errorf("unexpected social settings")
	}

	cfg, err = Load(required(nil))
	if err != nil || cfg.MetaAppSecret != "" || cfg.SocialDir != "" || cfg.SocialTokenKey != nil {
		t.Errorf("by default Meta should be off: %v", err)
	}

	for name, overrides := range map[string]map[string]string{
		"META_APP_SECRET":   {"META_APP_SECRET": "not-a-real-secret"},                               //nolint:gosec // fictional
		"META_VERIFY_TOKEN": {"META_APP_SECRET": "not-a-real-secret", "META_VERIFY_TOKEN": "short"}, //nolint:gosec // fictional
		"SOCIAL_TOKEN_KEY":  {"SOCIAL_DIR": "/tmp/social"},
	} {
		_, err := Load(required(overrides))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Load(%v) error = %v, want one about %s", overrides, err, name)
		}
		if err != nil && strings.Contains(err.Error(), "not-a-real-secret") {
			t.Errorf("the error echoes the app secret: %v", err)
		}
	}
	_, err = Load(required(map[string]string{"SOCIAL_TOKEN_KEY": "c2hvcnQ="})) //nolint:gosec // fictional
	if err == nil || !strings.Contains(err.Error(), "SOCIAL_TOKEN_KEY") || strings.Contains(err.Error(), "c2hvcnQ") {
		t.Errorf("a short key: error = %v", err)
	}
}

func TestLoadMetaApp(t *testing.T) {
	// Fictional values.
	const key = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	app := map[string]string{ //nolint:gosec // fictional values
		"META_APP_ID":       "1234567890123",
		"META_APP_SECRET":   "not-a-real-secret",
		"META_VERIFY_TOKEN": "a-verify-token-of-test",
		"SOCIAL_TOKEN_KEY":  key,
	}
	with := func(changes map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range app {
			out[k] = v
		}
		for k, v := range changes {
			if v == "" {
				delete(out, k)
			} else {
				out[k] = v
			}
		}
		return out
	}
	cfg, err := Load(required(app))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.MetaAppID != "1234567890123" || cfg.MetaGraphVersion != "" || cfg.SocialDir != "" {
		t.Errorf("unexpected Meta settings: %q %q %q", cfg.MetaAppID, cfg.MetaGraphVersion, cfg.SocialDir)
	}
	cfg, err = Load(required(with(map[string]string{"META_GRAPH_VERSION": "v26.0"})))
	if err != nil || cfg.MetaGraphVersion != "v26.0" {
		t.Errorf("META_GRAPH_VERSION v26.0: %q, %v", cfg.MetaGraphVersion, err)
	}

	// Half set up is refused at start-up, naming what is wrong.
	for name, changes := range map[string]map[string]string{
		"META_APP_ID: \"my-app\"":               {"META_APP_ID": "my-app"},
		"META_APP_ID and SOCIAL_DIR":            {"SOCIAL_DIR": "/tmp/social"},
		"META_APP_SECRET and META_VERIFY_TOKEN": {"META_APP_SECRET": "", "META_VERIFY_TOKEN": ""},
		"SOCIAL_TOKEN_KEY: is required with":    {"SOCIAL_TOKEN_KEY": ""},
		"META_GRAPH_VERSION":                    {"META_GRAPH_VERSION": "latest"},
	} {
		_, err := Load(required(with(changes)))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Load(%v) error = %v, want one about %s", changes, err, name)
		}
		if err != nil && (strings.Contains(err.Error(), "not-a-real-secret") || strings.Contains(err.Error(), key)) {
			t.Errorf("the error echoes a secret: %v", err)
		}
	}
}

func TestLoadErasureKey(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil || len(cfg.ErasureKey) != 32 {
		t.Fatalf("Load() = %d-byte key, %v", len(cfg.ErasureKey), err)
	}
	// Longer keys are fine.
	cfg, err = Load(required(map[string]string{"ERASURE_KEY": "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMD"}))
	if err != nil || len(cfg.ErasureKey) != 63 {
		t.Errorf("a longer key: %d bytes, %v", len(cfg.ErasureKey), err)
	}
	// Missing, short or not base64: the API refuses to start, and the
	// error never repeats the value.
	for name, value := range map[string]string{
		"missing": "", "blank": "   ", "short": "c2hvcnQ=", "not base64": "not-base64-c2hvcnQ!",
	} {
		_, err := Load(required(map[string]string{"ERASURE_KEY": value}))
		if err == nil || !strings.Contains(err.Error(), "ERASURE_KEY") {
			t.Errorf("%s: Load() error = %v, want one about ERASURE_KEY", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "c2hvcnQ") {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
}

func TestLoadWebhookSecretKey(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil || cfg.WebhookSecretKey != nil {
		t.Fatalf("without the key: %v, %v", cfg.WebhookSecretKey, err)
	}
	const key = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=" //nolint:gosec // fictional
	cfg, err = Load(required(map[string]string{"WEBHOOK_SECRET_KEY": key}))
	if err != nil || len(cfg.WebhookSecretKey) != 32 {
		t.Fatalf("with the key: %d bytes, %v", len(cfg.WebhookSecretKey), err)
	}
	_, err = Load(required(map[string]string{"WEBHOOK_SECRET_KEY": "c2hvcnQ="})) //nolint:gosec // fictional
	if err == nil || !strings.Contains(err.Error(), "WEBHOOK_SECRET_KEY") || strings.Contains(err.Error(), "c2hvcnQ") {
		t.Errorf("a short key: error = %v", err)
	}
}

func TestLoadPayments(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil || cfg.PaymentsTokenKey != nil || cfg.PaymentsDir != "" {
		t.Fatalf("payments are on by default: %+v, %v", cfg, err)
	}
	key := "bm90LWEtcmVhbC1rZXktbm90LWEtcmVhbC1rZXktISE=" // 32 bytes, fictional
	helcim := map[string]string{"PAYMENTS_TOKEN_KEY": key, "WEB_URL": "https://app.example.ca"}
	if cfg, err = Load(required(helcim)); err != nil || len(cfg.PaymentsTokenKey) != 32 || cfg.PaymentsDir != "" {
		t.Errorf("Helcim: %v", err)
	}
	standIn := map[string]string{"PAYMENTS_TOKEN_KEY": key, "PAYMENTS_DIR": "/tmp/payments", "WEB_URL": "https://app.example.ca"}
	if cfg, err = Load(required(standIn)); err != nil || cfg.PaymentsDir != "/tmp/payments" {
		t.Errorf("stand-in: %v", err)
	}

	// Half set up is refused at start-up, naming what is wrong, never the
	// secret.
	for name, changes := range map[string]map[string]string{
		"PAYMENTS_TOKEN_KEY: must be":  {"PAYMENTS_TOKEN_KEY": "notARealKey"},
		"WEB_URL: is required":         {"WEB_URL": ""},
		"PAYMENTS_DIR: needs":          {"PAYMENTS_TOKEN_KEY": "", "PAYMENTS_DIR": "/tmp/payments"},
		"STRIPE_SECRET_KEY: is no":     {"STRIPE_SECRET_KEY": "sk_test_notARealKey000"},
		"STRIPE_WEBHOOK_SECRET: is no": {"STRIPE_WEBHOOK_SECRET": "whsec_notARealSecret"}, //nolint:gosec // fictional
	} {
		env := map[string]string{}
		for k, v := range helcim {
			env[k] = v
		}
		for k, v := range changes {
			env[k] = v
		}
		_, err := Load(required(env))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Load(%v) error = %v, want one about %s", changes, err, name)
		}
		if err != nil && (strings.Contains(err.Error(), "notARealKey") || strings.Contains(err.Error(), "notARealSecret") ||
			strings.Contains(err.Error(), key)) {
			t.Errorf("the error echoes a secret: %v", err)
		}
	}
}

// Clicks are counted only where the worker sends email and is told to
// count them (decision 0061).
func TestClicksCounted(t *testing.T) {
	for _, c := range []struct {
		from   string
		clicks bool
		want   bool
	}{{"mail@example.org", true, true}, {"mail@example.org", false, false}, {"", true, false}, {"", false, false}} {
		if got := (Config{MailFrom: c.from, MailTrackClicks: c.clicks}).ClicksCounted(); got != c.want {
			t.Errorf("MailFrom %q, MailTrackClicks %v: ClicksCounted() = %v, want %v", c.from, c.clicks, got, c.want)
		}
	}
}

func TestLoadBilling(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil || cfg.BillingHelcimToken != "" || cfg.BillingDir != "" || cfg.BillingPlans != nil {
		t.Fatalf("billing is on by default: %+v, %v", cfg, err)
	}
	helcim := map[string]string{ //nolint:gosec // fictional values
		"BILLING_HELCIM_TOKEN":     "notARealHelcimToken0000",
		"BILLING_WEBHOOK_VERIFIER": "bm90QVJlYWxWZXJpZmllcjAwMDA=",
		"BILLING_PLANS":            "monthly=1001, yearly=1002",
	}
	cfg, err = Load(required(helcim))
	if err != nil || cfg.BillingHelcimToken != "notARealHelcimToken0000" || cfg.BillingPlans["monthly"] != "1001" ||
		cfg.BillingPlans["yearly"] != "1002" || cfg.BillingWebhookVerifier == "" {
		t.Errorf("Helcim: %+v, %v", cfg.BillingPlans, err)
	}
	// Billing is apart from payments: it does not turn them on.
	if cfg.PaymentsTokenKey != nil {
		t.Error("billing turned payments on")
	}
	// The webhook is optional, and WEB_URL is not needed.
	standIn := map[string]string{"BILLING_DIR": "/tmp/billing", "BILLING_PLANS": "yearly=1002"}
	if cfg, err = Load(required(standIn)); err != nil || cfg.BillingDir != "/tmp/billing" || len(cfg.BillingPlans) != 1 {
		t.Errorf("stand-in: %v", err)
	}

	for name, changes := range map[string]map[string]string{
		"BILLING_HELCIM_TOKEN and BILLING_DIR":   {"BILLING_DIR": "/tmp/billing"},
		"BILLING_HELCIM_TOKEN: is not":           {"BILLING_HELCIM_TOKEN": "notARealToken"},
		"BILLING_WEBHOOK_VERIFIER: is not":       {"BILLING_WEBHOOK_VERIFIER": "notARealVerifier!"},
		"BILLING_WEBHOOK_VERIFIER: needs":        {"BILLING_HELCIM_TOKEN": "", "BILLING_PLANS": ""},
		"BILLING_PLANS: is required":             {"BILLING_PLANS": ""},
		"BILLING_PLANS: must be":                 {"BILLING_PLANS": "weekly=1003"},
		"BILLING_PLANS: must be monthly":         {"BILLING_PLANS": "monthly=1001,monthly=1003"},
		"BILLING_PLANS: must be monthly=<":       {"BILLING_PLANS": "monthly=price_x"},
		"BILLING_PLANS: needs":                   {"BILLING_HELCIM_TOKEN": "", "BILLING_WEBHOOK_VERIFIER": ""},
		"BILLING_HELCIM_TOKEN: is not a Helcim ": {"BILLING_HELCIM_TOKEN": "notARealHelcim Token0000"}, //nolint:gosec // fictional
	} {
		env := map[string]string{}
		for k, v := range helcim {
			env[k] = v
		}
		for k, v := range changes {
			env[k] = v
		}
		_, err := Load(required(env))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Load(%v) error = %v, want one about %s", changes, err, name)
		}
		if err != nil && (strings.Contains(err.Error(), "notARealHelcim") || strings.Contains(err.Error(), "notARealVerifier")) {
			t.Errorf("the error echoes a secret: %v", err)
		}
	}
}

func TestLoadSignIn(t *testing.T) {
	const (
		key    = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=" //nolint:gosec // fictional
		client = "a-fictional-client-key-of-32-chars-or-more"   //nolint:gosec // fictional
		token  = "fictional-zitadel-pat"                        //nolint:gosec // fictional
	)
	cfg, err := Load(required(nil))
	if err != nil || cfg.SignInZitadelToken != "" {
		t.Fatalf("off by default: %v", err)
	}
	all := map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": key, "SIGNIN_CLIENT_KEY": client, "WEB_URL": "https://App.example.org"}
	cfg, err = Load(required(all))
	if err != nil || len(cfg.SignInStateKey) != 32 || cfg.SignInClientKey != client || cfg.SignInPasskeyDomain != "app.example.org" {
		t.Fatalf("on: %+v, %v", cfg.SignInPasskeyDomain, err)
	}
	all["SIGNIN_PASSKEY_DOMAIN"] = "example.org"
	if cfg, err = Load(required(all)); err != nil || cfg.SignInPasskeyDomain != "example.org" {
		t.Fatalf("domain: %q, %v", cfg.SignInPasskeyDomain, err)
	}
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no state key":   {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_CLIENT_KEY": client, "WEB_URL": "https://app.example.org"}, "SIGNIN_STATE_KEY"},
		"no client key":  {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": key, "WEB_URL": "https://app.example.org"}, "SIGNIN_CLIENT_KEY"},
		"no web URL":     {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": key, "SIGNIN_CLIENT_KEY": client}, "WEB_URL"},
		"short client":   {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": key, "SIGNIN_CLIENT_KEY": "short", "WEB_URL": "https://app.example.org"}, "SIGNIN_CLIENT_KEY"},
		"bad state key":  {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": "c2hvcnQ=", "SIGNIN_CLIENT_KEY": client, "WEB_URL": "https://app.example.org"}, "SIGNIN_STATE_KEY"},
		"bad domain":     {map[string]string{"SIGNIN_ZITADEL_TOKEN": token, "SIGNIN_STATE_KEY": key, "SIGNIN_CLIENT_KEY": client, "WEB_URL": "https://app.example.org", "SIGNIN_PASSKEY_DOMAIN": "https://app.example.org"}, "SIGNIN_PASSKEY_DOMAIN"}, //nolint:gosec // fictional
		"keys, no token": {map[string]string{"SIGNIN_STATE_KEY": key}, "SIGNIN_ZITADEL_TOKEN"},
	} {
		_, err := Load(required(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %s", name, err, c.want)
		}
		if err != nil && (strings.Contains(err.Error(), token) || strings.Contains(err.Error(), client)) {
			t.Errorf("%s: a secret is in the error", name)
		}
	}
}

func TestLoadErrorReportKey(t *testing.T) {
	const key = "a-fictional-error-report-key-of-32-or-more" //nolint:gosec // fictional
	cfg, err := Load(required(nil))
	if err != nil || cfg.ErrorReportKey != "" {
		t.Fatalf("off by default: %q, %v", cfg.ErrorReportKey, err)
	}
	if cfg, err = Load(required(map[string]string{"ERROR_REPORT_KEY": " " + key + " "})); err != nil || cfg.ErrorReportKey != key {
		t.Fatalf("on: %q, %v", cfg.ErrorReportKey, err)
	}
	_, err = Load(required(map[string]string{"ERROR_REPORT_KEY": "short-secret"}))
	if err == nil || !strings.Contains(err.Error(), "ERROR_REPORT_KEY") || strings.Contains(err.Error(), "short-secret") {
		t.Errorf("a short key: %v, want refused without the key in the error", err)
	}
}

func TestLoadAssist(t *testing.T) {
	cfg, err := Load(required(nil))
	if err != nil || cfg.AssistConfigured() || cfg.AssistMonthlyTokens != defaultAssistMonthlyTokens {
		t.Errorf("by default the assistants should be off: %+v %v", cfg.AssistConfigured(), err)
	}
	for _, overrides := range []map[string]string{
		{"ASSIST_MODEL": "bedrock"},
		{"ASSIST_MODEL": "bedrock-nova", "ENVIRONMENT": "local"},
		{"ASSIST_DIR": "/tmp/assist", "ASSIST_MONTHLY_TOKENS": "1000"},
	} {
		cfg, err := Load(required(overrides))
		if err != nil || !cfg.AssistConfigured() {
			t.Errorf("Load(%v): configured %v, error %v", overrides, cfg.AssistConfigured(), err)
		}
	}
	if cfg, _ := Load(required(map[string]string{"ASSIST_DIR": "/tmp/a", "ASSIST_MONTHLY_TOKENS": "1000"})); cfg.AssistMonthlyTokens != 1000 {
		t.Errorf("AssistMonthlyTokens = %d", cfg.AssistMonthlyTokens)
	}
	for name, overrides := range map[string]map[string]string{
		"ASSIST_MODEL and ASSIST_DIR": {"ASSIST_MODEL": "bedrock", "ASSIST_DIR": "/tmp/assist"},
		"ASSIST_MODEL":                {"ASSIST_MODEL": "openai"},
		"bedrock-nova":                {"ASSIST_MODEL": "bedrock-nova", "ENVIRONMENT": "staging"},
		"ASSIST_MONTHLY_TOKENS":       {"ASSIST_MONTHLY_TOKENS": "-5"},
	} {
		if _, err := Load(required(overrides)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Load(%v) error = %v, want one about %s", overrides, err, name)
		}
	}
}
