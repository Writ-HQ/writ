package e2e

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/signin"
)

type mailbox struct{ sent []messaging.Email }

func (m *mailbox) Send(_ context.Context, e messaging.Email) (string, error) {
	m.sent = append(m.sent, e)
	return "id", nil
}

// An account being created (decision 0069, phase 4) is kept sealed, seen
// only by naming it, and its code can be tried five times.
func TestSignUps(t *testing.T) {
	ctx := t.Context()
	inserter, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32) //nolint:gosec // a fictional key
	store, err := signin.NewSignUpStore(db.App, inserter, key)
	if err != nil {
		t.Fatal(err)
	}
	const code = "042137"
	email := uniqueEmail("signup")
	start := func(up signin.SignUp, expires time.Duration) uuid.UUID {
		t.Helper()
		id, err := store.Start(ctx, up, time.Now().Add(expires))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := signin.SignUp{NewAccount: signin.NewAccount{Email: email, GivenName: "Robin", FamilyName: "Example", Language: "fr"}, Code: code}
	id := start(person, time.Hour)

	t.Run("the database and the job hold nothing readable", func(t *testing.T) {
		var row, args string
		if err := db.Superuser.QueryRow(ctx, "SELECT s::text FROM sign_ups s WHERE id = $1", id).Scan(&row); err != nil {
			t.Fatal(err)
		}
		if err := db.App.QueryRow(ctx, "SELECT args::text FROM river.river_job WHERE kind = 'signin.sign_up' AND args->>'sign_up_id' = $1", id.String()).Scan(&args); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{email, code, "Robin"} {
			if strings.Contains(row, secret) || strings.Contains(args, secret) {
				t.Errorf("%q is readable", secret)
			}
		}
	})

	t.Run("a transaction sees only the one it names", func(t *testing.T) {
		other := start(person, time.Hour)
		err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
			count := func() (n int) {
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM sign_ups").Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			if n := count(); n != 0 {
				t.Errorf("%d seen without naming one", n)
			}
			if _, err := tx.Exec(ctx, "SELECT set_config('app.sign_up_id', $1, true)", id.String()); err != nil {
				return err
			}
			if n := count(); n != 1 {
				t.Errorf("%d seen naming one", n)
			}
			tag, err := tx.Exec(ctx, "UPDATE sign_ups SET tries = 0 WHERE id = $1", other)
			if err != nil || tag.RowsAffected() != 0 {
				t.Errorf("changed another: %v, %v", tag, err)
			}
			if _, err := tx.Exec(ctx, "SAVEPOINT a"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO sign_ups (id, sealed, expires_at) VALUES ($1, 'x', now())", uuid.New()); err == nil {
				t.Error("added one under another's id")
			}
			if _, err := tx.Exec(ctx, "ROLLBACK TO a"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM sign_ups"); err == nil {
				t.Error("the application deleted one")
			}
			_, err = tx.Exec(ctx, "ROLLBACK TO a")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("the code is emailed, or that there is an account", func(t *testing.T) {
		box := &mailbox{}
		w, err := signin.NewSignUpWorker(db.App, messaging.Mailer{Sender: box, From: "writ@example.org", WebURL: "https://app.example.org"}, key)
		if err != nil {
			t.Fatal(err)
		}
		existing := person
		existing.Existing, existing.Code = true, ""
		late := start(person, -time.Minute)
		for _, sid := range []uuid.UUID{id, start(existing, time.Hour), late, uuid.New()} {
			if err := w.Work(ctx, &river.Job[signin.SignUpArgs]{Args: signin.SignUpArgs{SignUpID: sid}}); err != nil {
				t.Fatal(err)
			}
		}
		if len(box.sent) != 2 || box.sent[0].To != email || !strings.Contains(box.sent[0].Text, code) || strings.Contains(box.sent[0].Text, "http") {
			t.Fatalf("sent %+v", box.sent)
		}
		if !strings.HasPrefix(box.sent[0].Subject, "Votre code") || strings.Contains(box.sent[0].Subject, code) {
			t.Errorf("subject = %q", box.sent[0].Subject)
		}
		if !strings.Contains(box.sent[1].HTML, "https://app.example.org/fr/login") || strings.Contains(box.sent[1].Text, code) {
			t.Errorf("the other email = %s", box.sent[1].HTML)
		}
	})

	t.Run("the code, then the account", func(t *testing.T) {
		if _, err := store.Verified(ctx, id); !errors.Is(err, signin.ErrExpired) {
			t.Fatalf("verified without the code: %v", err)
		}
		if right, err := store.Try(ctx, id, "000000"); err != nil || right {
			t.Fatalf("a wrong code = %v, %v", right, err)
		}
		if right, err := store.Try(ctx, id, code); err != nil || !right {
			t.Fatalf("the code = %v, %v", right, err)
		}
		if got, err := store.Verified(ctx, id); err != nil || got != person {
			t.Fatalf("verified = %+v, %v", got, err)
		}
		if err := store.Finish(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Verified(ctx, id); !errors.Is(err, signin.ErrExpired) {
			t.Fatalf("after the account: %v", err)
		}
	})

	t.Run("five tries, however they come", func(t *testing.T) {
		id := start(person, time.Hour)
		var wg sync.WaitGroup
		var mu sync.Mutex
		wrong := 0
		for range 12 {
			wg.Go(func() {
				right, err := store.Try(ctx, id, "000000")
				mu.Lock()
				defer mu.Unlock()
				if err == nil && !right {
					wrong++
				} else if !errors.Is(err, signin.ErrExpired) {
					t.Errorf("try = %v, %v", right, err)
				}
			})
		}
		wg.Wait()
		if wrong != 5 {
			t.Errorf("%d tries, want 5", wrong)
		}
		if right, err := store.Try(ctx, id, code); right || !errors.Is(err, signin.ErrExpired) {
			t.Errorf("the sixth = %v, %v", right, err)
		}
	})

	t.Run("not for an address with an account, nor too late", func(t *testing.T) {
		if right, err := store.Try(ctx, start(signin.SignUp{NewAccount: person.NewAccount, Existing: true}, time.Hour), ""); right || err != nil {
			t.Errorf("existing = %v, %v", right, err)
		}
		if _, err := store.Try(ctx, start(person, -time.Minute), code); !errors.Is(err, signin.ErrExpired) {
			t.Errorf("late = %v", err)
		}
	})

	t.Run("the purge removes those that ran out", func(t *testing.T) {
		old, live := start(person, -time.Minute), start(person, time.Hour)
		err := database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
			_, err := signin.PurgeSignUps(ctx, tx, time.Now())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM sign_ups WHERE id = ANY($1)", []uuid.UUID{old, live}).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%d left, %v", n, err)
		}
	})
}
