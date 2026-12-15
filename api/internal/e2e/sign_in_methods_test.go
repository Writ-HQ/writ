package e2e

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/signin"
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

// Each change queues its email with its event, and only when it happens;
// a change while signing in (ChangeAs) finds or makes the user first.
func TestSignInMethodChangesAreTold(t *testing.T) {
	ctx := t.Context()
	inserter, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	methods := auth.NewSignInMethods(db.App).WithNotify(signin.QueueMethodChanged(inserter))
	subject, email := newSubject(), uniqueEmail("told")

	// Someone who never reached the API, connecting Google while signing in.
	if err := methods.ChangeAs(ctx, subject, true, "google", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	api := newAPI(t, auth.Options{})
	p := personFor(t, api, subject, email)
	told := func() []string {
		t.Helper()
		rows, err := db.App.Query(ctx, "SELECT args->>'method' || ' ' || (args->>'added') FROM river.river_job WHERE kind = 'signin.method_changed' AND args->>'user_id' = $1 ORDER BY id", p.id.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	if got := told(); len(got) != 1 || got[0] != "google true" {
		t.Fatalf("told = %q", got)
	}
	if ev := accountEvents(t, p.id); len(ev) == 0 || ev[len(ev)-1].Type != "sign_in_method.added" || ev[len(ev)-1].Metadata["method"] != "google" {
		t.Fatalf("events = %+v", ev)
	}

	// A refused change queues nothing; a removal in Settings is told.
	before := len(accountEvents(t, p.id))
	if err := methods.Change(ctx, p.id, true, "passkey", func() error { return errors.New("refused") }); err == nil {
		t.Fatal("a refused change succeeded")
	}
	if err := methods.Change(ctx, p.id, false, "authenticator_app", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := told(); len(got) != 2 || got[1] != "authenticator_app false" || len(accountEvents(t, p.id)) != before+1 {
		t.Fatalf("told = %q", got)
	}

	// A disabled account changes nothing and hears nothing.
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", p.id); err != nil {
		t.Fatal(err)
	}
	made := false
	if err := methods.ChangeAs(ctx, subject, true, "passkey", func() error { made = true; return nil }); !errors.Is(err, auth.ErrAccountDisabled) || made {
		t.Fatalf("disabled: %v, made %v", err, made)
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
