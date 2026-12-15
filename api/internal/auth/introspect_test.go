package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
)

func introspector(t *testing.T, p *authtest.Provider, url, id string) *auth.Introspector {
	t.Helper()
	return auth.NewIntrospector(auth.NewVerifier(auth.VerifierConfig{
		Issuer: p.Issuer(), Audience: authtest.Audience, JWKSURL: p.JWKSURL(),
	}), auth.IntrospectionConfig{URL: url, ClientID: id, ClientSecret: authtest.IntrospectionSecret})
}

func TestIntrospectorAddsTheSignIn(t *testing.T) {
	p := authtest.NewProvider(t)
	v := introspector(t, p, p.IntrospectionURL(), authtest.IntrospectionClientID)
	signedIn := time.Now().Add(-time.Hour).Truncate(time.Second)
	claims, err := v.Verify(context.Background(), p.Sign(t, authtest.Token{Subject: "sub-1",
		Extra: map[string]any{"auth_time": signedIn.Unix(), "amr": []string{"user", "mfa"}}}))
	if err != nil {
		t.Fatal(err)
	}
	if !claims.AuthTime.Equal(signedIn) || len(claims.AuthMethods) != 2 || claims.AuthMethods[1] != "mfa" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestIntrospectorRefuses(t *testing.T) {
	p := authtest.NewProvider(t)
	ctx := context.Background()
	v := introspector(t, p, p.IntrospectionURL(), authtest.IntrospectionClientID)

	// The inner verifier's refusal comes first, without a call.
	if _, err := v.Verify(ctx, "not-a-token"); !errors.Is(err, auth.ErrInvalidToken) || p.IntrospectionCalls() != 0 {
		t.Fatalf("error = %v, calls %d", err, p.IntrospectionCalls())
	}
	p.SetInactive("sub-2", true)
	if _, err := v.Verify(ctx, p.Sign(t, authtest.Token{Subject: "sub-2"})); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("inactive: error = %v", err)
	}

	// The provider refusing Writ's own credentials, or down, or answering
	// nonsense, is unavailable, never a pass.
	token := p.Sign(t, authtest.Token{Subject: "sub-3"})
	if _, err := introspector(t, p, p.IntrospectionURL(), "someone-else").Verify(ctx, token); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("wrong client: error = %v", err)
	}
	for name, h := range map[string]http.HandlerFunc{
		"down":     func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusBadGateway) },
		"not json": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"another subject": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"active":true,"sub":"sub-x","auth_time":1}`))
		},
		"no sign-in time": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"active":true,"sub":"sub-3"}`)) },
	} {
		srv := httptest.NewServer(h)
		_, err := introspector(t, p, srv.URL, authtest.IntrospectionClientID).Verify(ctx, token)
		srv.Close()
		want := auth.ErrInvalidToken
		if name == "down" || name == "not json" {
			want = auth.ErrUnavailable
		}
		if !errors.Is(err, want) {
			t.Errorf("%s: error = %v, want %v", name, err, want)
		}
	}
}
