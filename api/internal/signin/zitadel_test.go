package signin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// stub answers each method and path with a status and a body, and keeps
// the requests' bodies.
type stub struct {
	answers map[string]struct {
		status int
		body   string
	}
	bodies map[string]map[string]any
	auth   []string
}

func newStub(t *testing.T) (*stub, *REST) {
	s := &stub{answers: map[string]struct {
		status int
		body   string
	}{}, bodies: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.RequestURI()
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			s.bodies[key] = m
		}
		a, ok := s.answers[key]
		if !ok {
			t.Errorf("unexpected request %s", key)
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	return s, NewREST(srv.URL+"/", "pat-1", nil)
}

func (s *stub) on(key string, status int, body string) {
	s.answers[key] = struct {
		status int
		body   string
	}{status, body}
}

func TestRESTSession(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("POST /v2/sessions", 201, `{"sessionId":"ses-1","sessionToken":"tok-1","challenges":{"webAuthN":{"publicKeyCredentialRequestOptions":{"publicKey":{"rpId":"app.example.org"}}}}}`)
	got, err := z.CreateSession(ctx, "sam@example.org", &Challenge{Domain: "app.example.org", Verify: true})
	if err != nil || got.ID != "ses-1" || got.Token != "tok-1" || got.WebAuthn["publicKey"] == nil {
		t.Fatalf("create = %+v, %v", got, err)
	}
	body := s.bodies["POST /v2/sessions"]
	if body["checks"].(map[string]any)["user"].(map[string]any)["loginName"] != "sam@example.org" {
		t.Fatalf("body = %v", body)
	}
	wa := body["challenges"].(map[string]any)["webAuthN"].(map[string]any)
	if wa["domain"] != "app.example.org" || wa["userVerificationRequirement"] != "USER_VERIFICATION_REQUIREMENT_REQUIRED" {
		t.Fatalf("challenge = %v", wa)
	}
	if s.auth[0] != "Bearer pat-1" {
		t.Fatalf("authorization = %q", s.auth[0])
	}

	s.on("PATCH /v2/sessions/ses-1", 200, `{"sessionToken":"tok-2"}`)
	got, err = z.Check(ctx, got, Factor{TOTP: "123456"}, nil)
	if err != nil || got.Token != "tok-2" {
		t.Fatalf("check = %+v, %v", got, err)
	}
	if b := s.bodies["PATCH /v2/sessions/ses-1"]; b["sessionToken"] != "tok-1" || b["checks"].(map[string]any)["totp"].(map[string]any)["code"] != "123456" {
		t.Fatalf("check body = %v", b)
	}

	s.on("GET /v2/sessions/ses-1?sessionToken=tok-2", 200, `{"session":{"factors":{"user":{"id":"u-1","verifiedAt":"2026-12-11T15:00:00Z"},"password":{"verifiedAt":"2026-12-11T15:00:01Z"},"webAuthN":{"verifiedAt":"2026-12-11T15:00:02Z","userVerified":true}}}}`)
	f, err := z.Factors(ctx, got)
	if err != nil || f.UserID != "u-1" || f.Password.IsZero() || !f.UserVerified || !f.TOTP.IsZero() {
		t.Fatalf("factors = %+v, %v", f, err)
	}

	s.on("GET /v2/users/u-1/authentication_methods", 200, `{"authMethodTypes":["AUTHENTICATION_METHOD_TYPE_PASSWORD","AUTHENTICATION_METHOD_TYPE_TOTP"]}`)
	m, err := z.Methods(ctx, "u-1")
	if err != nil || !has(m, methodTOTP) {
		t.Fatalf("methods = %v, %v", m, err)
	}

	s.on("GET /v2/settings/login", 200, `{"settings":{"forceMfa":true,"passwordCheckLifetime":"864000s","secondFactorCheckLifetime":"64800s","multiFactorCheckLifetime":"43200s","passkeysType":"PASSKEYS_TYPE_ALLOWED","secondFactors":["SECOND_FACTOR_TYPE_OTP"]}}`)
	st, err := z.Settings(ctx)
	if err != nil || !st.ForceMFA || st.PasswordCheck != 240*time.Hour || st.MultiFactorCheck != 12*time.Hour ||
		!st.PasskeysAllowed || !st.TOTPAllowed || st.U2FAllowed {
		t.Fatalf("settings = %+v, %v", st, err)
	}

	s.on("POST /v2/oidc/auth_requests/ar-1", 200, `{"callbackUrl":"https://app.example.org/api/auth/callback?code=c"}`)
	u, err := z.Finish(ctx, "ar-1", got)
	if err != nil || u != "https://app.example.org/api/auth/callback?code=c" {
		t.Fatalf("finish = %q, %v", u, err)
	}
	if b := s.bodies["POST /v2/oidc/auth_requests/ar-1"]["session"].(map[string]any); b["sessionId"] != "ses-1" || b["sessionToken"] != "tok-2" {
		t.Fatalf("finish body = %v", b)
	}
}

// The errors seen from Zitadel v4.21.0 (session-check.py).
func TestRESTErrors(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	ses := Session{ID: "ses-1", Token: "tok-1"}

	s.on("POST /v2/sessions", 404, `{"code":5,"message":"User could not be found (QUERY-Dfbg2)"}`)
	if _, err := z.CreateSession(ctx, "nobody@example.org", nil); !errors.Is(err, ErrUnknownUser) {
		t.Fatalf("unknown user: %v", err)
	}
	for _, c := range []struct {
		status int
		msg    string
		factor Factor
		want   error
	}{
		{400, "Password is invalid (COMMAND-3M0fs)", Factor{Password: "x"}, ErrWrongSecret},
		{400, "Errors.User.NotActive (SESSION-Gj4ko)", Factor{Password: "x"}, ErrLocked},
		{400, "Invalid code (EVENT-8isk2)", Factor{TOTP: "000000"}, ErrWrongCode},
		{401, "unauthenticated", Factor{Password: "x"}, ErrUnavailable},
		{503, "", Factor{Password: "x"}, ErrUnavailable},
	} {
		body, _ := json.Marshal(map[string]any{"message": c.msg})
		s.on("PATCH /v2/sessions/ses-1", c.status, string(body))
		if _, err := z.Check(ctx, ses, c.factor, nil); !errors.Is(err, c.want) {
			t.Errorf("%d %q: %v, want %v", c.status, c.msg, err, c.want)
		}
	}

	s.on("GET /v2/oidc/auth_requests/ar-gone", 404, `{"message":"not found"}`)
	if _, err := z.AuthRequest(ctx, "ar-gone"); !errors.Is(err, ErrAuthRequest) {
		t.Fatalf("auth request: %v", err)
	}
	s.on("GET /v2/oidc/auth_requests/ar-x", 403, `{"message":"no permission"}`)
	if _, err := z.AuthRequest(ctx, "ar-x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("auth request refused to the client: %v", err)
	}

	down := NewREST("http://127.0.0.1:1", "pat-1", &http.Client{Timeout: time.Second})
	if _, err := down.Settings(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestRESTSetup(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()

	s.on("POST /v2/users/u-1/totp", 200, `{"uri":"otpauth://totp/Writ:sam@example.org?secret=FICTIONAL","secret":"FICTIONAL"}`)
	uri, secret, err := z.AddTOTP(ctx, "u-1")
	if err != nil || secret != "FICTIONAL" || uri == "" {
		t.Fatalf("add totp = %q %q, %v", uri, secret, err)
	}
	s.on("POST /v2/users/u-1/totp/verify", 400, `{"message":"Invalid code (EVENT-8isk2)"}`)
	if err := z.VerifyTOTP(ctx, "u-1", "000000"); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("wrong code: %v", err)
	}
	s.on("POST /v2/users/u-1/totp/verify", 200, `{}`)
	if err := z.VerifyTOTP(ctx, "u-1", "123456"); err != nil || s.bodies["POST /v2/users/u-1/totp/verify"]["code"] != "123456" {
		t.Fatalf("verify: %v", err)
	}

	s.on("POST /v2/users/u-1/passkeys", 200, `{"passkeyId":"pk-1","publicKeyCredentialCreationOptions":{"publicKey":{"rp":{"id":"app.example.org"}}}}`)
	id, opts, err := z.StartWebAuthn(ctx, "u-1", "app.example.org", true)
	if err != nil || id != "pk-1" || opts["publicKey"] == nil || s.bodies["POST /v2/users/u-1/passkeys"]["domain"] != "app.example.org" {
		t.Fatalf("start passkey = %q %v, %v", id, opts, err)
	}
	s.on("POST /v2/users/u-1/u2f", 200, `{"u2fId":"key-1","publicKeyCredentialCreationOptions":{"publicKey":{}}}`)
	if id, _, err := z.StartWebAuthn(ctx, "u-1", "app.example.org", false); err != nil || id != "key-1" {
		t.Fatalf("start key = %q, %v", id, err)
	}

	s.on("POST /v2/users/u-1/passkeys/pk-1", 200, `{}`)
	if err := z.FinishWebAuthn(ctx, "u-1", "pk-1", true, map[string]any{"id": "c"}, "Passkey, 2026-12-11"); err != nil {
		t.Fatal(err)
	}
	if b := s.bodies["POST /v2/users/u-1/passkeys/pk-1"]; b["passkeyName"] != "Passkey, 2026-12-11" || b["publicKeyCredential"] == nil {
		t.Fatalf("finish passkey body = %v", b)
	}
	s.on("POST /v2/users/u-1/u2f/key-1", 400, `{"message":"invalid credential"}`)
	if err := z.FinishWebAuthn(ctx, "u-1", "key-1", false, map[string]any{"id": "c"}, "Security key, 2026-12-11"); !errors.Is(err, ErrWrongSecret) {
		t.Fatalf("refused key: %v", err)
	}
	if b := s.bodies["POST /v2/users/u-1/u2f/key-1"]; b["tokenName"] != "Security key, 2026-12-11" {
		t.Fatalf("finish key body = %v", b)
	}
}

func TestRESTAccount(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("POST /v2/sessions", 201, `{"sessionId":"ses-1","sessionToken":"tok-1"}`)
	got, err := z.CreateUserSession(ctx, "u-1")
	if err != nil || got.ID != "ses-1" || s.bodies["POST /v2/sessions"]["checks"].(map[string]any)["user"].(map[string]any)["userId"] != "u-1" {
		t.Fatalf("session = %+v, %v", got, err)
	}
	// As v4.21.0 answers; a key never finished is left out.
	s.on("POST /v2/users/u-1/passkeys/_search", 200, `{"result":[{"id":"p-1","state":"AUTH_FACTOR_STATE_READY","name":"Passkey, 2026-12-11"},{"id":"p-2","state":"AUTH_FACTOR_STATE_NOT_READY"}]}`)
	s.on("POST /v2/users/u-1/authentication_factors/_search", 200, `{"result":[{"state":"AUTH_FACTOR_STATE_READY","u2f":{"id":"k-1","name":"Key"}},{"state":"AUTH_FACTOR_STATE_READY","otp":{}}]}`)
	s.on("POST /v2/users/u-1/links/_search", 200, `{"result":[{"idpId":"9","userId":"f/1","userName":"robin@example.org"},{"idpId":"gone","userId":"x"}]}`)
	s.on("GET /v2/settings/login/idps", 200, idps)
	r, err := z.Registered(ctx, "u-1")
	if err != nil || !r.App || len(r.Passkeys) != 1 || r.Passkeys[0].Name != "Passkey, 2026-12-11" || len(r.SecurityKeys) != 1 || r.SecurityKeys[0].ID != "k-1" {
		t.Fatalf("registered = %+v, %v", r, err)
	}
	if len(r.Links) != 2 || r.Links[0] != (Link{ProviderID: "9", ExternalID: "f/1", UserName: "robin@example.org", Kind: Facebook}) || r.Links[1].Kind != "" {
		t.Fatalf("links = %+v", r.Links)
	}
	s.on("DELETE /v2/users/u-1/links/9/f%2F1", 200, `{}`)
	if err := z.RemoveMethod(ctx, "u-1", MethodProvider, r.Links[0].id()); err != nil {
		t.Fatal(err)
	}
	for method, path := range map[Method]string{MethodPasskey: "/passkeys/x-1", MethodSecurityKey: "/u2f/x-1", MethodApp: "/totp", MethodProvider: "/links/x-1/"} { //nolint:gosec // paths, not credentials
		s.on("DELETE /v2/users/u-1"+path, 200, `{}`)
		if err := z.RemoveMethod(ctx, "u-1", method, "x-1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.RemoveMethod(ctx, "u-1", "sms", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown method: %v", err)
	}
}

func TestLifetime(t *testing.T) {
	if lifetime("64800s") != 18*time.Hour || lifetime("") != 0 || lifetime("soon") != 0 {
		t.Fatal("lifetime")
	}
}

func TestRESTPasswordReset(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("POST /v2/users", 200, `{"result":[{"userId":"u-1","state":"USER_STATE_ACTIVE","human":{"email":{"email":"sam@example.org","isVerified":true}}}]}`)
	if got, err := z.FindUser(ctx, "Sam@example.org"); err != nil || got != (Found{ID: "u-1", Email: "sam@example.org", Active: true}) {
		t.Fatalf("found = %+v, %v", got, err)
	}
	s.on("POST /v2/users", 200, `{"result":[{"userId":"u-1","state":"USER_STATE_LOCKED","human":{"email":{"email":"sam@example.org"}}}]}`)
	if got, err := z.FindUser(ctx, "sam@example.org"); err != nil || got != (Found{ID: "u-1"}) {
		t.Fatalf("locked and unverified = %+v, %v", got, err)
	}
	s.on("POST /v2/users", 200, `{"details":{}}`)
	if _, err := z.FindUser(ctx, "nobody@example.org"); !errors.Is(err, ErrUnknownUser) {
		t.Fatalf("nobody = %v", err)
	}
	s.on("GET /v2/settings/password/complexity", 200, `{"settings":{"minLength":"8","requiresUppercase":true,"requiresNumber":true}}`)
	if got, err := z.PasswordRules(ctx); err != nil || got != (PasswordRules{MinLength: 8, Uppercase: true, Number: true}) {
		t.Fatalf("rules = %+v, %v", got, err)
	}
	s.on("POST /v2/users/u-1/password_reset", 200, `{"verificationCode":"ABC123"}`)
	if got, err := z.PasswordResetCode(ctx, "u-1"); err != nil || got != "ABC123" {
		t.Fatalf("code = %q, %v", got, err)
	}
	// returnCode, or Zitadel would email the code itself.
	if _, ok := s.bodies["POST /v2/users/u-1/password_reset"]["returnCode"]; !ok {
		t.Fatal("did not ask for the code")
	}
	for _, tt := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `{}`, nil},
		{400, `{"message":"Password is too short (DOMAIN-HuJf6)"}`, ErrPasswordRules},
		{400, `{"message":"Code is invalid (CODE-woT0xc)"}`, ErrWrongCode},
		{400, `{"message":"Code not found (COMMAND-2M9fs)"}`, ErrWrongCode},
		{503, `{}`, ErrUnavailable},
	} {
		s.on("POST /v2/users/u-1/password", tt.status, tt.body)
		if err := z.ResetPassword(ctx, "u-1", "ABC123", "Another-pass-2!"); !errors.Is(err, tt.want) {
			t.Errorf("%d %s = %v, want %v", tt.status, tt.body, err, tt.want)
		}
	}
}

// As v4.21.0 answers.
const idps = `{"identityProviders":[
	{"id":"7","name":"Google","type":"IDENTITY_PROVIDER_TYPE_GOOGLE"},
	{"id":"8","name":"Work","type":"IDENTITY_PROVIDER_TYPE_AZURE_AD"},
	{"id":"9","name":"Facebook","type":"IDENTITY_PROVIDER_TYPE_OAUTH"},
	{"id":"10","name":"Another","type":"IDENTITY_PROVIDER_TYPE_OAUTH"},
	{"id":"11","name":"Second","type":"IDENTITY_PROVIDER_TYPE_GOOGLE"}]}`

func TestRESTProviders(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("GET /v2/settings/login/idps", 200, idps)
	list, err := z.Providers(ctx)
	if err != nil || len(list) != 3 || list[0] != (Provider{"7", Google}) || list[1] != (Provider{"8", Microsoft}) || list[2] != (Provider{"9", Facebook}) {
		t.Fatalf("providers = %+v, %v", list, err)
	}
	s.on("POST /v2/idp_intents", 200, `{"authUrl":"https://provider.example.org/x"}`)
	to, err := z.StartIntent(ctx, "7", "https://app.example.org/ok", "https://app.example.org/no")
	if err != nil || to != "https://provider.example.org/x" || s.bodies["POST /v2/idp_intents"]["urls"].(map[string]any)["successUrl"] != "https://app.example.org/ok" {
		t.Fatalf("start = %q, %v", to, err)
	}
	s.on("POST /v2/idp_intents", 200, `{"formData":{}}`)
	if _, err := z.StartIntent(ctx, "7", "a", "b"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no address: %v", err)
	}

	in := Intent{ID: "in-1", Token: "t-1"}
	// A generic OAuth provider: only what it said itself.
	s.on("POST /v2/idp_intents/in-1", 200, `{"idpInformation":{"oauth":{"accessToken":"x"},"idpId":"9","userId":"f-1","rawInformation":{"RawInfo":{"email":"robin@example.org","first_name":"Robin","last_name":"Example"}}},"addHumanUser":{"profile":{"preferredLanguage":"und"},"email":{"sendCode":{}}}}`)
	who, err := z.ReadIntent(ctx, in)
	if err != nil || who != (Identity{ProviderID: "9", ExternalID: "f-1", Email: "robin@example.org", GivenName: "Robin", FamilyName: "Example"}) {
		t.Fatalf("facebook = %+v, %v", who, err)
	}
	s.on("POST /v2/idp_intents/in-1", 200, `{"userId":"u-1","idpInformation":{"idpId":"7","userId":"g-1","userName":"robin@example.org"},"addHumanUser":{"profile":{"givenName":"Robin","familyName":"Example"},"email":{"email":"robin@example.org","isVerified":true}}}`)
	who, err = z.ReadIntent(ctx, in)
	if err != nil || !who.EmailVerified || who.UserID != "u-1" || who.Email != "robin@example.org" {
		t.Fatalf("google = %+v, %v", who, err)
	}
	s.on("POST /v2/idp_intents/in-1", 400, `{"message":"Intent has not succeeded (COMMAND-Df4bw)"}`)
	if _, err := z.ReadIntent(ctx, in); !errors.Is(err, ErrAuthRequest) {
		t.Fatalf("used: %v", err)
	}

	s.on("POST /v2/sessions", 201, `{"sessionId":"s-1","sessionToken":"tok"}`)
	ses, err := z.CreateIntentSession(ctx, "u-1", in)
	checks := s.bodies["POST /v2/sessions"]["checks"].(map[string]any)
	if err != nil || ses.ID != "s-1" || checks["idpIntent"].(map[string]any)["idpIntentToken"] != "t-1" || checks["user"].(map[string]any)["userId"] != "u-1" {
		t.Fatalf("session = %+v, %v, %v", ses, err, checks)
	}
	s.on("POST /v2/users/u-1/links", 200, `{}`)
	l := Link{ProviderID: "7", ExternalID: "g-1", UserName: "robin@example.org"}
	if err := z.AddLink(ctx, "u-1", l); err != nil || s.bodies["POST /v2/users/u-1/links"]["idpLink"].(map[string]any)["userId"] != "g-1" {
		t.Fatalf("link = %v", err)
	}
	s.on("POST /v2/users/human", 201, `{"userId":"u-2"}`)
	s.on("GET /v2/users/u-2", 200, `{}`)
	if _, err := z.CreateUser(ctx, account("robin@example.org"), "", &l); err != nil {
		t.Fatal(err)
	}
	if b := s.bodies["POST /v2/users/human"]; b["password"] != nil || len(b["idpLinks"].([]any)) != 1 {
		t.Fatalf("create = %v", b)
	}
}

// Zitadel cannot find a user for a moment after creating it.
func TestRESTCreateUserWaitsUntilFound(t *testing.T) {
	var looked int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{"userId":"u-1"}`)
			return
		}
		if looked++; looked < 3 {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	if id, err := NewREST(srv.URL, "pat-1", nil).CreateUser(context.Background(), account("robin@example.org"), "pw", nil); err != nil || id != "u-1" || looked != 3 {
		t.Fatalf("created %q, %v after looking %d times", id, err, looked)
	}
}
