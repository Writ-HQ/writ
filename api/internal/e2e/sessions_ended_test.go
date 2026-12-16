package e2e

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// A password reset ends every login that started before it, refreshed
// tokens included: Zitadel keeps them working, so the API refuses them
// by the sign-in time introspection gives (decision 0069).
func TestPasswordResetEndsEveryLogin(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	signedIn := time.Now().Add(-30 * time.Minute)
	sign := func(authTime time.Time) string {
		return api.idp.Sign(t, authtest.Token{Subject: subject, Extra: map[string]any{"auth_time": authTime.Unix()}})
	}
	before := sign(signedIn)
	if rec := getMe(t, api, before); rec.Code != http.StatusOK {
		t.Fatalf("before the reset: status = %d", rec.Code)
	}

	err := auth.NewPasswordResets(db.App).Reset(t.Context(), subject, func(pgx.Tx, uuid.UUID) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	// The token from before, and one refreshed since: the same sign-in.
	for name, token := range map[string]string{"the same token": before, "a refreshed token": sign(signedIn)} {
		rec := getMe(t, api, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", name, rec.Code)
		}
		if body := decode[oapi.Error](t, rec); body.Code != apierror.SessionEnded {
			t.Errorf("%s: code = %q, want session_ended", name, body.Code)
		}
	}
	// Signing in again works.
	if rec := getMe(t, api, sign(time.Now().Add(2*time.Second))); rec.Code != http.StatusOK {
		t.Fatalf("a new sign-in: status = %d", rec.Code)
	}
}

// A reset that fails at the identity provider ends nothing.
func TestFailedResetEndsNothing(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	token := api.idp.Sign(t, authtest.Token{Subject: subject, Extra: map[string]any{"auth_time": time.Now().Add(-time.Minute).Unix()}})
	getMe(t, api, token)
	err := auth.NewPasswordResets(db.App).Reset(t.Context(), subject, func(pgx.Tx, uuid.UUID) error { return errors.New("the provider refused") })
	if err == nil {
		t.Fatal("the reset did not fail")
	}
	if rec := getMe(t, api, token); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// A token Zitadel no longer holds valid is refused, and each token is
// asked about once while its answer is kept.
func TestIntrospection(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	token := api.idp.Sign(t, authtest.Token{Subject: subject})
	calls := api.idp.IntrospectionCalls()
	for range 3 {
		if rec := getMe(t, api, token); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	if got := api.idp.IntrospectionCalls() - calls; got != 1 {
		t.Errorf("introspection calls = %d, want 1", got)
	}

	api.idp.SetInactive(subject, true)
	if rec := getMe(t, api, token); rec.Code != http.StatusOK {
		t.Fatalf("within the kept answer: status = %d", rec.Code)
	}
	api.Advance(6 * time.Minute)
	rec := getMe(t, api, token)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("inactive: status = %d, want 401", rec.Code)
	}
	if body := decode[oapi.Error](t, rec); body.Code != apierror.Unauthenticated {
		t.Errorf("code = %q, want unauthenticated", body.Code)
	}
}
