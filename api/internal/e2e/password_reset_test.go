package e2e

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/signin"
)

// A password reset (decision 0069, phase 3) is recorded, and its emails
// queued, with it and only when it happens; a job holds no working link.
func TestPasswordResets(t *testing.T) {
	ctx := t.Context()
	inserter, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	users := auth.NewPasswordResets(db.App)
	store, err := signin.NewResetStore(users, inserter, make([]byte, 32)) //nolint:gosec // a fictional key
	if err != nil {
		t.Fatal(err)
	}
	subject, email := newSubject(), uniqueEmail("reset")
	const token = "a-link-that-works"

	// Someone who never reached the API gets a user and the link.
	if err := store.SendLink(ctx, signin.Found{ID: subject, Email: email, Active: true}, "fr", token); err != nil {
		t.Fatal(err)
	}
	api := newAPI(t, auth.Options{})
	p := personFor(t, api, subject, email)
	if got, err := users.Address(ctx, p.id); err != nil || got != email {
		t.Fatalf("address = %q, %v", got, err)
	}
	jobsOf := func(kind string) []string {
		rows, err := db.App.Query(ctx, "SELECT args::text FROM river.river_job WHERE kind = $1 AND args->>'user_id' = $2", kind, p.id.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var args string
			if err := rows.Scan(&args); err != nil {
				t.Fatal(err)
			}
			out = append(out, args)
		}
		return out
	}
	links := jobsOf("signin.reset_link")
	if len(links) != 1 || strings.Contains(links[0], token) || strings.Contains(links[0], email) {
		t.Fatalf("link jobs = %v", links)
	}
	var args signin.ResetLinkArgs
	if err := json.Unmarshal([]byte(links[0]), &args); err != nil || args.Sealed == "" || args.Language != "fr" {
		t.Fatalf("args = %+v, %v", args, err)
	}

	before := len(accountEvents(t, p.id))
	refused := errors.New("refused")
	if err := store.Reset(ctx, subject, "en", func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("a refused reset: %v", err)
	}
	if n := len(jobsOf("signin.password_changed")); n != 0 || len(accountEvents(t, p.id)) != before {
		t.Fatalf("a refused reset left %d jobs", n)
	}
	if err := store.Reset(ctx, subject, "en", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	events := accountEvents(t, p.id)[before:]
	if len(events) != 1 || events[0].Type != "password.reset" || len(events[0].Metadata) != 0 {
		t.Fatalf("events = %+v", events)
	}
	if n := len(jobsOf("signin.password_changed")); n != 1 {
		t.Fatalf("%d emails queued", n)
	}

	// A new address at the identity provider is the one written to.
	moved := uniqueEmail("reset")
	if err := store.SendLink(ctx, signin.Found{ID: subject, Email: moved, Active: true}, "en", token); err != nil {
		t.Fatal(err)
	}
	if got, err := users.Address(ctx, p.id); err != nil || got != moved {
		t.Fatalf("new address = %q, %v", got, err)
	}

	// An account disabled in Writ gets no link and no reset.
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", p.id); err != nil {
		t.Fatal(err)
	}
	if err := store.SendLink(ctx, signin.Found{ID: subject, Email: moved, Active: true}, "en", token); err != nil {
		t.Fatal(err)
	}
	if n := len(jobsOf("signin.reset_link")); n != 2 {
		t.Fatalf("%d links queued", n)
	}
	if err := store.Reset(ctx, subject, "en", func() error { t.Error("changed"); return nil }); !errors.Is(err, signin.ErrExpired) {
		t.Fatalf("a disabled account: %v", err)
	}
	if got, err := users.Address(ctx, p.id); err != nil || got != "" {
		t.Fatalf("a disabled account's address = %q, %v", got, err)
	}
}
