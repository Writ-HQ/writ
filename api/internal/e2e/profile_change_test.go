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

// A name or address changed on the profile page (decision 0071) is Writ's
// at once; an address change is recorded, and the old address told, only
// when the identity provider took it. The job holds no readable address.
func TestProfileChanges(t *testing.T) {
	ctx := t.Context()
	inserter, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	store, err := signin.NewProfileStore(auth.NewProfileChanges(db.App), inserter, make([]byte, 32)) //nolint:gosec // a fictional key
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(t, auth.Options{})
	old := uniqueEmail("profile")
	p := personFor(t, api, newSubject(), old)
	resets := auth.NewPasswordResets(db.App)

	if err := store.Rename(ctx, p.id, "Robin Example"); err != nil {
		t.Fatal(err)
	}
	if got := me(t, api, p.token); got.DisplayName != "Robin Example" {
		t.Fatalf("name = %q", got.DisplayName)
	}

	jobs := func() []string {
		rows, err := db.App.Query(ctx, "SELECT args::text FROM river.river_job WHERE kind = 'signin.email_changed' AND args->>'user_id' = $1", p.id.String())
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

	before := len(accountEvents(t, p.id))
	moved := uniqueEmail("profile")
	refused := errors.New("refused")
	if err := store.ChangeEmail(ctx, p.id, moved, "fr", func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("a refused change: %v", err)
	}
	if got, _ := resets.Address(ctx, p.id); got != old || len(jobs()) != 0 || len(accountEvents(t, p.id)) != before {
		t.Fatalf("a refused change left address %q, %d jobs", got, len(jobs()))
	}

	if err := store.ChangeEmail(ctx, p.id, moved, "fr", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := resets.Address(ctx, p.id); err != nil || got != moved {
		t.Fatalf("address = %q, %v", got, err)
	}
	events := accountEvents(t, p.id)[before:]
	if len(events) != 1 || events[0].Type != "profile.email_changed" || len(events[0].Metadata) != 0 {
		t.Fatalf("events = %+v", events)
	}
	queued := jobs()
	if len(queued) != 1 || strings.Contains(queued[0], old) || strings.Contains(queued[0], moved) {
		t.Fatalf("jobs = %v", queued)
	}
	var args signin.EmailChangedArgs
	if err := json.Unmarshal([]byte(queued[0]), &args); err != nil || args.Sealed == "" || args.Language != "fr" {
		t.Fatalf("args = %+v, %v", args, err)
	}

	// Not an address: nothing is stored.
	if err := store.ChangeEmail(ctx, p.id, "nope", "en", func() error { t.Error("changed"); return nil }); err == nil {
		t.Fatal("stored a broken address")
	}
}
