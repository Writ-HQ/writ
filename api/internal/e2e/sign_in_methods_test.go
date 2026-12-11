package e2e

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/auth"
)

// Changes to how someone signs in are recorded with them, and only when
// they happen (decision 0069, phase 2b).
func TestSignInMethodChangesAreRecorded(t *testing.T) {
	api := newAPI(t, auth.Options{})
	p := newPersonWithEmail(t, api, uniqueEmail("methods"))
	other := newPersonWithEmail(t, api, uniqueEmail("methods"))
	before := len(accountEvents(t, p.id))
	otherBefore := len(accountEvents(t, other.id))
	methods := auth.NewSignInMethods(db.App)

	if err := methods.Change(t.Context(), p.id, true, "passkey", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if err := methods.Change(t.Context(), p.id, true, "passkey", func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("a refused change: %v", err)
	}
	if err := methods.Change(t.Context(), p.id, false, "authenticator_app", func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	got := accountEvents(t, p.id)[before:]
	if len(got) != 2 || got[0].Type != "sign_in_method.added" || got[0].Metadata["method"] != "passkey" ||
		got[1].Type != "sign_in_method.removed" || got[1].Metadata["method"] != "authenticator_app" {
		t.Fatalf("events = %+v", got)
	}
	if n := len(accountEvents(t, other.id)); n != otherBefore {
		t.Fatalf("another person has %d new events", n-otherBefore)
	}
}

func TestSignInMethodsNeedASignIn(t *testing.T) {
	api := newAPI(t, auth.Options{})
	if rec := call(t, api, person{}, http.MethodGet, "/v1/me/sign-in-methods", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without a token = %d", rec.Code)
	}
	// This server runs no sign-in pages of its own.
	p := newPersonWithEmail(t, api, uniqueEmail("methods"))
	if rec := call(t, api, p, http.MethodGet, "/v1/me/sign-in-methods", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("not set up = %d %s", rec.Code, rec.Body)
	}
}
