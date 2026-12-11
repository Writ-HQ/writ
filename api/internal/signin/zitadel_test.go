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

	s.on("GET /v2/settings/login", 200, `{"settings":{"forceMfa":true,"passwordCheckLifetime":"864000s","secondFactorCheckLifetime":"64800s","multiFactorCheckLifetime":"43200s"}}`)
	st, err := z.Settings(ctx)
	if err != nil || !st.ForceMFA || st.PasswordCheck != 240*time.Hour || st.MultiFactorCheck != 12*time.Hour {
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
	if err := z.AuthRequest(ctx, "ar-gone"); !errors.Is(err, ErrAuthRequest) {
		t.Fatalf("auth request: %v", err)
	}
	s.on("GET /v2/oidc/auth_requests/ar-x", 403, `{"message":"no permission"}`)
	if err := z.AuthRequest(ctx, "ar-x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("auth request refused to the client: %v", err)
	}

	down := NewREST("http://127.0.0.1:1", "pat-1", &http.Client{Timeout: time.Second})
	if _, err := down.Settings(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestLifetime(t *testing.T) {
	if lifetime("64800s") != 18*time.Hour || lifetime("") != 0 || lifetime("soon") != 0 {
		t.Fatal("lifetime")
	}
}
