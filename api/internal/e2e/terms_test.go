package e2e

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// The terms an account agreed to on creation (decision 0074) belong to that
// account: recorded before its first request, and found again when its
// owner signs in.
func TestTermsRecords(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	at := time.Date(2026, 12, 12, 17, 30, 0, 0, time.UTC)
	if err := auth.NewTermsRecords(db.App).Accepted(t.Context(), subject, "Robin Example", "fr", "2026-12-12", at); err != nil {
		t.Fatal(err)
	}

	robin := personFor(t, api, subject, uniqueEmail("robin"))
	var got []authdb.TermsAcceptance
	err := database.WithUser(t.Context(), db.App, robin.id, func(tx pgx.Tx) error {
		var err error
		got, err = authdb.New(tx).ListTermsAcceptancesForCurrentUser(t.Context())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Version != "2026-12-12" || !got[0].AcceptedAt.Equal(at) || got[0].UserID != robin.id {
		t.Fatalf("records = %+v", got)
	}

	t.Run("no one else sees them", func(t *testing.T) {
		other := newPersonWithEmail(t, api, uniqueEmail("alex"))
		err := database.WithUser(t.Context(), db.App, other.id, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM terms_acceptances WHERE user_id = $1", robin.id).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("another account sees %d of Robin's records", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("an unknown version is refused", func(t *testing.T) {
		if err := auth.NewTermsRecords(db.App).Accepted(t.Context(), newSubject(), "Sam Example", "en", "latest", at); err == nil {
			t.Fatal("recorded a version that is not a date")
		}
	})
}
