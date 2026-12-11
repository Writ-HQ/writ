package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

// Retention deletes the picture of a signup form deleted more than 90
// days ago (decision 0045), and API key usage counts older than a year
// (decision 0056). Newer ones stay.
func TestRetentionRemovesOldFormPicturesAndKeyUses(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	store := newStore(t)
	now := time.Now()

	// Forms deleted 91 days ago in tenant a, and 89 days ago in tenant b,
	// each with a picture.
	type form struct{ id, picture uuid.UUID }
	forms := map[uuid.UUID]form{}
	for tenant, age := range map[uuid.UUID]time.Duration{f.a.tenant.ID: 91 * 24 * time.Hour, f.b.tenant.ID: 89 * 24 * time.Hour} {
		picture := uuid.Must(uuid.NewV7())
		var id uuid.UUID
		user := f.a.user.ID
		if tenant == f.b.tenant.ID {
			user = f.b.user.ID
		}
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO signup_forms (tenant_id, public_key, name, title_en, title_fr, created_by,
				picture_id, picture_key, picture_width, picture_height, deleted_at)
			VALUES ($1, substr(md5(random()::text), 1, 12), 'Newsletter', 'Newsletter', 'Infolettre', $2, $3, $4, 10, 10, $5) RETURNING id`,
			tenant, user, picture, files.FormPictureKey(tenant, picture), now.Add(-age)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := store.Put(ctx, files.FormPictureKey(tenant, picture), []byte{0xFF, 0xD8, 0xFF}); err != nil {
			t.Fatal(err)
		}
		forms[tenant] = form{id, picture}
	}

	// Usage counts of a key in tenant a, 366 days old and 364 days old.
	key, _ := seedAPIKey(t, f.a.tenant.ID, f.a.user.ID, "")
	for _, days := range []int{366, 364} {
		if _, err := db.Superuser.Exec(ctx, "INSERT INTO api_key_uses (tenant_id, api_key_id, day, requests) VALUES ($1, $2, current_date - $3::int, 5)",
			f.a.tenant.ID, key, days); err != nil {
			t.Fatal(err)
		}
	}

	purged, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	if purged.Pictures != 1 {
		t.Errorf("purged pictures = %d, want 1", purged.Pictures)
	}
	if purged.APIKeyUses != 1 {
		t.Errorf("purged API key usage counts = %d, want 1", purged.APIKeyUses)
	}

	hasPicture := func(id uuid.UUID) bool {
		var has bool
		if err := db.Superuser.QueryRow(ctx, "SELECT picture_key IS NOT NULL FROM signup_forms WHERE id = $1", id).Scan(&has); err != nil {
			t.Fatal(err)
		}
		return has
	}
	old, recent := forms[f.a.tenant.ID], forms[f.b.tenant.ID]
	if hasPicture(old.id) || !hasPicture(recent.id) {
		t.Error("retention cleared the wrong form's picture")
	}
	if _, err := store.Get(ctx, files.FormPictureKey(f.a.tenant.ID, old.picture)); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old form's picture file: %v", err)
	}
	if _, err := store.Get(ctx, files.FormPictureKey(f.b.tenant.ID, recent.picture)); err != nil {
		t.Errorf("the recent form's picture file: %v", err)
	}

	var days []int
	rows, err := db.Superuser.Query(ctx, "SELECT current_date - day FROM api_key_uses WHERE api_key_id = $1", key)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d int
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		days = append(days, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 || days[0] != 364 {
		t.Errorf("usage counts left, days old = %v, want [364]", days)
	}
}
