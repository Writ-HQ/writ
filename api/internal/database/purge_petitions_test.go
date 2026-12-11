package database_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/purge"
)

// Retention removes petitions deleted more than 90 days ago with their
// signatures, and signatures never confirmed that ran out; erasing a
// person removes their signatures (decision 0068).
func TestPurgeRemovesPetitions(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	store := newStore(t)
	now := time.Now()
	// Tenant a's petition was deleted 91 days ago, tenant b's 89 days
	// ago; tenant b's stranger's signature ran out a minute ago.
	a, b := seedPetitions(t, f.a.tenant.ID, f.a.person.ID), seedPetitions(t, f.b.tenant.ID, f.b.person.ID)
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE petitions SET deleted_at = $2 WHERE id = $1", []any{a.petitionID, now.Add(-91 * 24 * time.Hour)}},
		{"UPDATE petitions SET deleted_at = $2 WHERE id = $1", []any{b.petitionID, now.Add(-89 * 24 * time.Hour)}},
		{"UPDATE petition_signatures SET created_at = $2, expires_at = $3 WHERE id = $1",
			[]any{b.pendingID, now.Add(-7*24*time.Hour - time.Minute), now.Add(-time.Minute)}},
	} {
		if _, err := db.Superuser.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	purged, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	// Tenant a's petition and both its signatures; tenant b's stranger.
	if purged.Petitions != 4 {
		t.Errorf("purged petitions and signatures = %d, want 4", purged.Petitions)
	}
	exists := func(table string, id uuid.UUID) bool {
		var there bool
		if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM "+table+" WHERE id = $1)", id).Scan(&there); err != nil {
			t.Fatal(err)
		}
		return there
	}
	if exists("petitions", a.petitionID) || exists("petition_signatures", a.signatureID) || exists("petition_signatures", a.pendingID) {
		t.Error("tenant a's petition deleted 91 days ago is still there")
	}
	if !exists("petitions", b.petitionID) || !exists("petition_signatures", b.signatureID) || exists("petition_signatures", b.pendingID) {
		t.Error("retention removed tenant b's petition, or kept the signature that ran out")
	}
	if !exists("people", f.a.person.ID) {
		t.Error("the person who signed went with the petition")
	}

	// Erasing tenant b's person takes their signature.
	erased, err := purge.Erase(ctx, db.Owner, store, testErasureKey, f.b.tenant.ID, f.b.person.ID, "Ticket 68")
	if err != nil {
		t.Fatal(err)
	}
	if erased.Petitions != 1 || exists("petition_signatures", b.signatureID) {
		t.Errorf("erasing a person removed %d signatures; theirs is there: %v", erased.Petitions, exists("petition_signatures", b.signatureID))
	}
}
