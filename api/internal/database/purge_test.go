package database_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/purge"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// testErasureKeyBytes is a fictional erasure key: 32 bytes of 0x07.
var testErasureKeyBytes = bytes.Repeat([]byte{0x07}, 32)

// testErasureKey keys the fingerprints these tests keep.
var testErasureKey = func() contacts.ErasureKey {
	k, err := contacts.NewErasureKey(testErasureKeyBytes)
	if err != nil {
		panic(err)
	}
	return k
}()

func TestOnlyTheOwnerPurgesAndOnlyWhilePurging(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	t.Run("the application role cannot", func(t *testing.T) {
		if err := database.WithPurge(ctx, db.App, f.a.tenant.ID, func(pgx.Tx) error {
			t.Error("fn ran for writ_app")
			return nil
		}); !errors.Is(err, database.ErrNotPurging) {
			t.Errorf("WithPurge as writ_app = %v, want ErrNotPurging", err)
		}
		// Setting the flag by hand changes nothing: no privilege, and
		// purging() is false.
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			var purging bool
			err := tx.QueryRow(ctx, "SELECT set_config('app.purging', 'on', true), purging()").Scan(new(string), &purging)
			if err == nil && purging {
				t.Error("purging() is true for writ_app")
			}
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "DELETE FROM audit_log WHERE id = $1", f.a.event.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("the owner cannot without the flag", func(t *testing.T) {
		err := database.WithTenant(ctx, db.Owner, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM case_events WHERE tenant_id = $1", f.a.tenant.ID)
			return err
		})
		// No policy lets the row go, so nothing is deleted.
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM case_events WHERE tenant_id = $1", f.a.tenant.ID).Scan(&n); err != nil || n == 0 {
			t.Errorf("case events left = %d (%v)", n, err)
		}
	})

	t.Run("the owner deletes within the tenant while purging", func(t *testing.T) {
		err := database.WithPurge(ctx, db.Owner, f.a.tenant.ID, func(tx pgx.Tx) error {
			for _, id := range []uuid.UUID{f.b.event.ID, f.a.event.ID} {
				tag, err := tx.Exec(ctx, "DELETE FROM audit_log WHERE id = $1", id)
				if err != nil {
					return err
				}
				if want := int64(map[bool]int{true: 1, false: 0}[id == f.a.event.ID]); tag.RowsAffected() != want {
					t.Errorf("deleting audit event of tenant %v: %d rows, want %d", id == f.a.event.ID, tag.RowsAffected(), want)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("append-only still refuses update and truncate", func(t *testing.T) {
		for _, sql := range []string{"UPDATE audit_log SET action = 'tampered'", "TRUNCATE audit_log", "UPDATE security_events SET event_type = 'auth.mfa_required'", "TRUNCATE security_events"} {
			err := database.WithPurge(ctx, db.Owner, f.b.tenant.ID, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, sql)
				if err == nil && tag.RowsAffected() != 0 {
					t.Errorf("%s changed %d rows", sql, tag.RowsAffected())
				}
				return err
			})
			if err != nil {
				requireSQLState(t, err, insufficientPrivilege)
			} else if sql[0] == 'T' {
				t.Errorf("%s was allowed", sql)
			}
		}
	})

	t.Run("the owner sees every tenant only while purging", func(t *testing.T) {
		var ids []uuid.UUID
		err := database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
			rows, _ := tx.Query(ctx, "SELECT id FROM tenants")
			var err error
			ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, id := range ids {
			if id == f.a.tenant.ID || id == f.b.tenant.ID {
				found++
			}
		}
		if found != 2 {
			t.Errorf("found %d of the fixture's tenants", found)
		}
	})
}

func TestEraseRemovesOnePersonFromOneTenant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	// The person works at an organisation and is someone's parent: the
	// link and the relationship go, the organisation and the other person
	// stay.
	var org, child uuid.UUID
	for _, step := range []struct {
		sql  string
		args []any
		dest *uuid.UUID
	}{
		{"INSERT INTO organisations (tenant_id, name) VALUES ($1, 'Example Food Bank') RETURNING id", []any{f.a.tenant.ID}, &org},
		{"INSERT INTO people (tenant_id, first_name) VALUES ($1, 'Kim') RETURNING id", []any{f.a.tenant.ID}, &child},
	} {
		if err := db.Superuser.QueryRow(ctx, step.sql, step.args...).Scan(step.dest); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Superuser.Exec(ctx, "INSERT INTO person_organisations (tenant_id, person_id, organisation_id) VALUES ($1, $2, $3)", f.a.tenant.ID, f.a.person.ID, org); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, "INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'parent')", f.a.tenant.ID, f.a.person.ID, child); err != nil {
		t.Fatal(err)
	}
	// A call logged on their record, and one deleted since (decision 0054).
	if _, err := db.Superuser.Exec(ctx, `INSERT INTO activities (tenant_id, person_id, kind, summary, occurred_at, deleted_at)
		VALUES ($1, $2, 'call', 'Asked about the garden', now(), NULL), ($1, $2, 'note', 'Old note', now(), now())`, f.a.tenant.ID, f.a.person.ID); err != nil {
		t.Fatal(err)
	}
	// A task about them, and one about no one, which stays (decision 0055).
	if _, err := db.Superuser.Exec(ctx, `INSERT INTO tasks (tenant_id, title, person_id)
		VALUES ($1, 'Call back about the garden', $2), ($1, 'Order stamps', NULL)`, f.a.tenant.ID, f.a.person.ID); err != nil {
		t.Fatal(err)
	}
	// Their membership and its term; the type stays (decision 0062).
	seedMembership(t, f.a.tenant.ID, f.a.person.ID, nil)
	// Their place on a shift, the hours they gave and their skills; the
	// shift, the skill and a stranger's hold on it stay (decision 0063).
	seedShifts(t, f.a.tenant.ID, f.a.person.ID)
	// An automatic welcome they were sent, and a reminder to a member,
	// which stays (decision 0051).
	if _, err := db.Superuser.Exec(ctx, `INSERT INTO automatic_sends (tenant_id, kind, occasion, person_id, email, language, unsubscribe_token_hash)
		VALUES ($1, 'welcome', 'signup:1', $2, 'alex@example.test', 'en', $3)`, f.a.tenant.ID, f.a.person.ID, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, `INSERT INTO automatic_sends (tenant_id, kind, occasion, user_id, email, language)
		VALUES ($1, 'case_quiet', 'case:1', $2, 'member@example.test', 'both')`, f.a.tenant.ID, f.a.user.ID); err != nil {
		t.Fatal(err)
	}
	// A monthly payment they made, which stays without them (decision 0057).
	paid := seedPayments(t, f.a.tenant.ID, f.a.person.ID, f.a.user.ID, "erase")
	before := visibleRows(t, db.Superuser)
	// Each tenant's import file, and a file of tenant a's no row points
	// at, as a failed upload could leave.
	store := newStore(t)
	stray := files.ExportKey(f.a.tenant.ID, uuid.Must(uuid.NewV7()))
	keys := []string{files.ImportKey(f.a.tenant.ID, f.a.imported.ID), files.ImportKey(f.b.tenant.ID, f.b.imported.ID), stray}
	for _, key := range keys {
		if err := store.Put(ctx, key, []byte("first\nAlex\n")); err != nil {
			t.Fatal(err)
		}
	}

	erased, err := purge.Erase(ctx, db.Owner, store, testErasureKey, f.a.tenant.ID, f.a.person.ID, "Ticket 12")
	if err != nil {
		t.Fatal(err)
	}
	if erased.People != 1 || erased.Cases != 1 || erased.Imports != 1 || erased.Conversations != 1 || erased.Fingerprints != 2 || erased.Activities != 2 || erased.Tasks != 1 ||
		erased.Memberships != 1 || erased.Volunteering != 2 {
		t.Errorf("erased = %+v", erased)
	}
	after := visibleRows(t, db.Superuser)
	// The person, their email, phone, tag, field value, consent, case,
	// note and history, their place among a mailing's recipients, the
	// signup they confirmed, their conversation on Facebook and its
	// message, and their household, which no one else lives in. One audit
	// event and two fingerprints (the email and the phone) are added. The mailing, the form and the Page stay.
	for table, gone := range map[string]int{
		"people": 1, "person_emails": 1, "person_phones": 1, "person_tags": 1, "person_field_values": 1,
		"consent_events": 1, "cases": 1, "case_notes": 1, "households": 1, "mailing_recipients": 1, "audit_log": -1,
		"signup_submissions": 1, "mailings": 0, "email_suppressions": 0, "signup_forms": 0,
		"social_threads": 1, "social_messages": 1, "social_accounts": 0, "social_posts": 0, "social_media": 0,
		"erased_fingerprints":  -2,
		"person_organisations": 1, "person_relationships": 1, "organisations": 0,
		"activities":      2,
		"automatic_sends": 1,
		"payments":        0, "payment_subscriptions": 0, "payment_accounts": 0, "payment_events": 0, "payment_checkouts": 0,
		"tasks":              1,
		"person_memberships": 1, "membership_terms": 1, "membership_cancellations": 1, "membership_types": 0,
		"shift_signups": 1, "volunteer_hours": 1, "volunteer_profiles": 1, "shifts": 0, "volunteer_skills": 0,
	} {
		if before[table]-after[table] != gone {
			t.Errorf("%s: %d rows removed, want %d", table, before[table]-after[table], gone)
		}
	}
	var payer, payerName, payerEmail, subscriber *string
	var amount int64
	if err := db.Superuser.QueryRow(ctx, `SELECT p.person_id::text, p.payer_name, p.payer_email, p.amount_cents, s.person_id::text
		FROM payments p JOIN payment_subscriptions s ON s.id = p.subscription_id WHERE p.id = $1`, paid.payment).
		Scan(&payer, &payerName, &payerEmail, &amount, &subscriber); err != nil {
		t.Fatal(err)
	}
	if payer != nil || payerName != nil || payerEmail != nil || subscriber != nil || amount != 1000 {
		t.Errorf("after erasing, the payment is %v %v %v %v, amount %d", payer, payerName, payerEmail, subscriber, amount)
	}
	var events int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM case_events WHERE case_id = $1", f.a.caseRow.ID).Scan(&events); err != nil || events != 0 {
		t.Errorf("case events left = %d (%v)", events, err)
	}
	// The tenant's import lost its file, in the database and in the
	// store, and so did the stray file; the other tenant's kept everything.
	var status string
	var key *string
	if err := db.Superuser.QueryRow(ctx, "SELECT status, file_key FROM imports WHERE id = $1", f.a.imported.ID).Scan(&status, &key); err != nil {
		t.Fatal(err)
	}
	if status != "expired" || key != nil {
		t.Errorf("import = %s with key %v", status, key)
	}
	for i, k := range keys {
		_, err := store.Get(ctx, k)
		if gone := errors.Is(err, files.ErrNotFound); gone != (i != 1) {
			t.Errorf("file %d: gone = %v (%v)", i, gone, err)
		}
	}
	if err := db.Superuser.QueryRow(ctx, "SELECT status FROM imports WHERE id = $1", f.b.imported.ID).Scan(&status); err != nil || status != "uploaded" {
		t.Errorf("other tenant's import = %s (%v)", status, err)
	}
	for _, id := range []uuid.UUID{f.b.person.ID, f.b.household.ID, f.b.caseRow.ID} {
		var n int
		err := db.Superuser.QueryRow(ctx,
			"SELECT (SELECT count(*) FROM people WHERE id = $1) + (SELECT count(*) FROM households WHERE id = $1) + (SELECT count(*) FROM cases WHERE id = $1)", id).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("other tenant's row %s: %d (%v)", id, n, err)
		}
	}

	// The person is not in the other tenant, and is gone from this one.
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, f.b.tenant.ID, f.a.person.ID, "Ticket 12"); !errors.Is(err, purge.ErrNoSuchPerson) {
		t.Errorf("erasing in the other tenant = %v, want ErrNoSuchPerson", err)
	}
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, f.a.tenant.ID, f.a.person.ID, "Ticket 12"); !errors.Is(err, purge.ErrNoSuchPerson) {
		t.Errorf("erasing again = %v, want ErrNoSuchPerson", err)
	}
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, f.b.tenant.ID, f.b.person.ID, " "); !errors.Is(err, purge.ErrInvalidReason) {
		t.Errorf("erasing without a reason = %v, want ErrInvalidReason", err)
	}
	if _, err := purge.Erase(ctx, db.App, newStore(t), testErasureKey, f.b.tenant.ID, f.b.person.ID, "Ticket 12"); !errors.Is(err, database.ErrNotPurging) {
		t.Errorf("erasing as writ_app = %v, want ErrNotPurging", err)
	}
}

func TestErasedFingerprintsAreTheTenantsAndOnlyThePurgeWritesThem(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, f.a.tenant.ID, f.a.person.ID, "Ticket 12"); err != nil {
		t.Fatal(err)
	}
	count := func(tenantID uuid.UUID) int {
		t.Helper()
		var n int
		if err := inTenant(t, tenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM erased_fingerprints").Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Each tenant was seeded with one.
	if a, b := count(f.a.tenant.ID), count(f.b.tenant.ID); a != 3 || b != 1 {
		t.Errorf("fingerprints seen by tenant a = %d, b = %d; want 3 and 1", a, b)
	}
	// The application role reads its tenant's, and changes nothing.
	for _, stmt := range []string{
		"INSERT INTO erased_fingerprints (tenant_id, kind, fingerprint) VALUES (current_tenant_id(), 'email', decode(repeat('00', 32), 'hex'))",
		"UPDATE erased_fingerprints SET kind = 'phone'",
		"DELETE FROM erased_fingerprints",
	} {
		requireSQLState(t, inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt)
			return err
		}), insufficientPrivilege)
	}
	// The owner adds them only while purging, and only to that tenant.
	err := database.WithTenant(ctx, db.Owner, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO erased_fingerprints (tenant_id, kind, fingerprint) VALUES (current_tenant_id(), 'email', decode(repeat('00', 32), 'hex'))")
		return err
	})
	requireSQLState(t, err, insufficientPrivilege)
	err = database.WithPurge(ctx, db.Owner, f.a.tenant.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO erased_fingerprints (tenant_id, kind, fingerprint) VALUES ($1, 'email', decode(repeat('00', 32), 'hex'))", f.b.tenant.ID)
		return err
	})
	requireSQLState(t, err, insufficientPrivilege)
	if b := count(f.b.tenant.ID); b != 1 {
		t.Errorf("tenant b has %d fingerprints", b)
	}
}

// TestErasedFingerprintsAreKeyed checks what an erasure leaves in the
// database: for each address and number, an HMAC under a key the database
// does not hold, never the value or a hash anyone could compute from it.
func TestErasedFingerprintsAreKeyed(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	tenant := f.a.tenant.ID
	// Without the key nothing is erased.
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), contacts.ErasureKey{}, tenant, f.a.person.ID, "Ticket 12"); !errors.Is(err, contacts.ErrNoErasureKey) {
		t.Fatalf("erasing without a key = %v", err)
	}
	if _, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, tenant, f.a.person.ID, "Ticket 12"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Superuser.Query(ctx,
		"SELECT kind, fingerprint FROM erased_fingerprints WHERE tenant_id = $1 ORDER BY kind", tenant)
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string][][]byte{}
	for rows.Next() {
		var kind string
		var fp []byte
		if err := rows.Scan(&kind, &fp); err != nil {
			t.Fatal(err)
		}
		kept[kind] = append(kept[kind], fp)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	mac := func(key []byte, kind, value string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte("writ-erased-v2\x00"))
		m.Write(tenant[:])
		m.Write([]byte(kind + "\x00" + value))
		return m.Sum(nil)
	}
	unkeyed := func(kind, value string) [][]byte {
		h := sha256.New()
		h.Write([]byte("writ-erased-v1\x00"))
		h.Write(tenant[:])
		h.Write([]byte(kind + "\x00" + value))
		bare := sha256.Sum256([]byte(value))
		return [][]byte{h.Sum(nil), bare[:], []byte(value)}
	}
	has := func(list [][]byte, want []byte) bool {
		for _, b := range list {
			if bytes.Equal(b, want) {
				return true
			}
		}
		return false
	}
	// The fixture's person: alex@example.test and +17095550142.
	for kind, value := range map[string]string{"email": "alex@example.test", "phone": "+17095550142"} {
		if !has(kept[kind], mac(testErasureKeyBytes, kind, value)) {
			t.Errorf("no keyed fingerprint of the %s", kind)
		}
		for _, u := range unkeyed(kind, value) {
			if has(kept[kind], u) {
				t.Errorf("the %s is kept as itself or as an unkeyed hash", kind)
			}
		}
		// Under another key it would not match: the key, which the
		// database does not hold, is what makes it match.
		if has(kept[kind], mac(bytes.Repeat([]byte{0x08}, 32), kind, value)) {
			t.Errorf("the %s matches under another key", kind)
		}
	}
	// Nowhere in the table is the value itself.
	var n int
	if err := db.Superuser.QueryRow(ctx, `SELECT count(*) FROM erased_fingerprints
		WHERE position(convert_to('alex@example.test', 'UTF8') IN fingerprint) > 0
		   OR position(convert_to('7095550142', 'UTF8') IN fingerprint) > 0`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows holding the value: %d, %v", n, err)
	}
}

func TestRetentionRemovesOnlyWhatIsOld(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	// Tenant a's person was deleted 91 days ago; tenant b's 89 days ago.
	// Tenant a's audit event is three years old. Tenant a's unconfirmed
	// request expired a minute ago; tenant b's is still within its 7 days.
	now := time.Now()
	expired := addPendingSignup(t, f.a, "sam@example.test")
	waiting := addPendingSignup(t, f.b, "sam@example.test")
	// Tenant b deleted a conversation with someone not among its people a
	// minute ago: it cannot be restored, so it goes at once.
	var deletedThread uuid.UUID
	err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		var err error
		if deletedThread, err = q.StartThread(ctx, socialdb.StartThreadParams{
			AccountID: f.b.account.ID, ParticipantID: metaID(), At: now,
		}); err != nil {
			return err
		}
		mid := "m_" + metaID()
		if _, err := q.AddReceived(ctx, socialdb.AddReceivedParams{
			ThreadID: deletedThread, AccountID: f.b.account.ID, Direction: "in", ExternalID: &mid,
			Attachments: []string{"image"}, Status: "received", OccurredAt: now,
		}); err != nil {
			return err
		}
		_, err = q.DeleteThread(ctx, deletedThread)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE people SET deleted_at = $2 WHERE id = $1", []any{f.a.person.ID, now.Add(-91 * 24 * time.Hour)}},
		{"UPDATE people SET deleted_at = $2 WHERE id = $1", []any{f.b.person.ID, now.Add(-89 * 24 * time.Hour)}},
		{"UPDATE signup_submissions SET created_at = $2, expires_at = $3 WHERE id = $1",
			[]any{expired.ID, now.Add(-7*24*time.Hour - time.Minute), now.Add(-time.Minute)}},
		{"UPDATE social_threads SET deleted_at = $2 WHERE id = $1", []any{deletedThread, now.Add(-time.Minute)}},
		// Posts deleted 91 and 89 days ago.
		{"UPDATE social_posts SET deleted_at = $2 WHERE id = $1", []any{f.a.post.ID, now.Add(-91 * 24 * time.Hour)}},
		{"UPDATE social_posts SET deleted_at = $2 WHERE id = $1", []any{f.b.post.ID, now.Add(-89 * 24 * time.Hour)}},
	} {
		if _, err := db.Superuser.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	// The audit log refuses UPDATE from everyone, so the old event is
	// written old. The superuser may insert into it.
	var oldEvent uuid.UUID
	err = db.Superuser.QueryRow(ctx, `
		INSERT INTO audit_log (tenant_id, action, entity_type, metadata, created_at)
		VALUES ($1, 'tenant.updated', 'tenant', '{}', $2) RETURNING id`,
		f.a.tenant.ID, now.Add(-3*365*24*time.Hour)).Scan(&oldEvent)
	if err != nil {
		t.Fatal(err)
	}

	// Tenant a's import is 31 days old: its file goes. Tenant b's is new.
	store := newStore(t)
	oldKey, newKey := files.ImportKey(f.a.tenant.ID, f.a.imported.ID), files.ImportKey(f.b.tenant.ID, f.b.imported.ID)
	for _, key := range []string{oldKey, newKey} {
		if err := store.Put(ctx, key, []byte("first\nAlex\n")); err != nil {
			t.Fatal(err)
		}
	}
	// The trigger that keeps updated_at current is off for this one
	// transaction, so the import can be made old.
	err = pgx.BeginFunc(ctx, db.Superuser, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE imports SET updated_at = $2 WHERE id = $1", f.a.imported.ID, now.Add(-31*24*time.Hour))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Pictures (decision 0034): each post's, and two of tenant b's on no
	// post, one for two days and one for an hour.
	looseOld, looseNew := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		for _, id := range []uuid.UUID{looseOld, looseNew} {
			if _, err := socialdb.New(tx).CreateMedia(ctx, socialdb.CreateMediaParams{
				ID: id, FileKey: files.MediaKey(f.b.tenant.ID, id), ByteSize: 1, Width: 1, Height: 1, UploadedBy: f.b.user.ID,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pictureKeys := map[uuid.UUID]string{
		f.a.media.ID: files.MediaKey(f.a.tenant.ID, f.a.media.ID), f.b.media.ID: files.MediaKey(f.b.tenant.ID, f.b.media.ID),
		looseOld: files.MediaKey(f.b.tenant.ID, looseOld), looseNew: files.MediaKey(f.b.tenant.ID, looseNew),
	}
	for _, key := range pictureKeys {
		if err := store.Put(ctx, key, []byte{0xFF, 0xD8, 0xFF}); err != nil {
			t.Fatal(err)
		}
	}
	err = pgx.BeginFunc(ctx, db.Superuser, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE social_media SET updated_at = $2 WHERE id = $1", looseOld, now.Add(-48*time.Hour))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Organisations deleted 91 and 89 days ago, each with someone linked
	// (decision 0049): the old one and its link go, the other stays.
	orgs := map[uuid.UUID]time.Duration{}
	for tenant, age := range map[uuid.UUID]time.Duration{f.a.tenant.ID: 91 * 24 * time.Hour, f.b.tenant.ID: 89 * 24 * time.Hour} {
		var org, kim uuid.UUID
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO organisations (tenant_id, name, deleted_at) VALUES ($1, 'Example Club', $2) RETURNING id",
			tenant, now.Add(-age)).Scan(&org); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO people (tenant_id, first_name) VALUES ($1, 'Kim') RETURNING id", tenant).Scan(&kim); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Superuser.Exec(ctx, "INSERT INTO person_organisations (tenant_id, person_id, organisation_id, deleted_at) VALUES ($1, $2, $3, $4)",
			tenant, kim, org, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		orgs[org] = age
	}

	// Activities (decision 0054): one on tenant a's person, purged with
	// them; tenant b's deleted 91 days ago goes, and 89 days ago stays.
	activityAges := map[uuid.UUID]*time.Duration{}
	for _, a := range []struct {
		tenant, person uuid.UUID
		deleted        *time.Duration
	}{
		{f.a.tenant.ID, f.a.person.ID, nil},
		{f.b.tenant.ID, f.b.person.ID, new(91 * 24 * time.Hour)},
		{f.b.tenant.ID, f.b.person.ID, new(89 * 24 * time.Hour)},
	} {
		var deletedAt *time.Time
		if a.deleted != nil {
			deletedAt = new(now.Add(-*a.deleted))
		}
		var id uuid.UUID
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO activities (tenant_id, person_id, kind, summary, occurred_at, deleted_at)
			VALUES ($1, $2, 'call', 'A call', $3, $4) RETURNING id`, a.tenant, a.person, now.Add(-100*24*time.Hour), deletedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		activityAges[id] = a.deleted
	}

	// Tasks (decision 0055): one about tenant a's person, purged with
	// them; tenant b's deleted 91 days ago goes, and 89 days ago stays.
	taskAges := map[uuid.UUID]*time.Duration{}
	for _, tk := range []struct {
		tenant  uuid.UUID
		person  *uuid.UUID
		deleted *time.Duration
	}{
		{f.a.tenant.ID, &f.a.person.ID, nil},
		{f.b.tenant.ID, nil, new(91 * 24 * time.Hour)},
		{f.b.tenant.ID, nil, new(89 * 24 * time.Hour)},
	} {
		var deletedAt *time.Time
		if tk.deleted != nil {
			deletedAt = new(now.Add(-*tk.deleted))
		}
		var id uuid.UUID
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO tasks (tenant_id, title, person_id, deleted_at)
			VALUES ($1, 'A task', $2, $3) RETURNING id`, tk.tenant, tk.person, deletedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		taskAges[id] = tk.deleted
	}

	// Memberships (decision 0062): one of tenant a's person, purged with
	// them; tenant b's deleted 91 days ago goes, and 89 days ago stays,
	// each with its term.
	membershipAges := map[uuid.UUID]*time.Duration{}
	for _, ms := range []struct {
		tenant, person uuid.UUID
		deleted        *time.Duration
	}{
		{f.a.tenant.ID, f.a.person.ID, nil},
		{f.b.tenant.ID, f.b.person.ID, new(91 * 24 * time.Hour)},
		{f.b.tenant.ID, f.b.person.ID, new(89 * 24 * time.Hour)},
	} {
		var deletedAt *time.Time
		if ms.deleted != nil {
			deletedAt = new(now.Add(-*ms.deleted))
		}
		membershipAges[seedMembership(t, ms.tenant, ms.person, deletedAt)] = ms.deleted
	}

	// Shifts (decision 0063): tenant a's person's place and hours go with
	// them. In tenant b, a shift deleted 91 days ago goes with its place,
	// and the hours given on it stay, without it; one deleted 89 days ago
	// stays; hours deleted 91 days ago go; a hold that ran out goes and
	// one still held stays.
	seedShifts(t, f.a.tenant.ID, f.a.person.ID)
	old, recent := seedShifts(t, f.b.tenant.ID, f.b.person.ID), seedShifts(t, f.b.tenant.ID, f.b.person.ID)
	var deletedHours uuid.UUID
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE shifts SET deleted_at = $2 WHERE id = $1", []any{old.shiftID, now.Add(-91 * 24 * time.Hour)}},
		{"UPDATE shifts SET deleted_at = $2 WHERE id = $1", []any{recent.shiftID, now.Add(-89 * 24 * time.Hour)}},
		{"UPDATE shift_signups SET held_until = $2 WHERE id = $1", []any{old.holdID, now.Add(-time.Minute)}},
	} {
		if _, err := db.Superuser.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO volunteer_hours (tenant_id, person_id, worked_on, minutes, deleted_at)
		VALUES ($1, $2, current_date, 60, $3) RETURNING id`, f.b.tenant.ID, f.b.person.ID, now.Add(-91*24*time.Hour)).Scan(&deletedHours); err != nil {
		t.Fatal(err)
	}

	purged, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	// a's place and hours; b's old shift, its place and expired hold, and
	// the deleted hours.
	if purged.Volunteering != 6 {
		t.Errorf("volunteering purged = %d, want 6", purged.Volunteering)
	}
	for _, c := range []struct {
		what string
		sql  string
		id   uuid.UUID
		want int
	}{
		{"shift deleted 91 days ago", "SELECT count(*) FROM shifts WHERE id = $1", old.shiftID, 0},
		{"its place", "SELECT count(*) FROM shift_signups WHERE id = $1", old.signupID, 0},
		{"its hold", "SELECT count(*) FROM shift_signups WHERE id = $1", old.holdID, 0},
		{"the hours given on it, without it", "SELECT count(*) FROM volunteer_hours WHERE id = $1 AND shift_id IS NULL AND signup_id IS NULL", old.hoursID, 1},
		{"shift deleted 89 days ago", "SELECT count(*) FROM shifts WHERE id = $1", recent.shiftID, 1},
		{"its place", "SELECT count(*) FROM shift_signups WHERE id = $1", recent.signupID, 1},
		{"its hold, still held", "SELECT count(*) FROM shift_signups WHERE id = $1", recent.holdID, 1},
		{"hours deleted 91 days ago", "SELECT count(*) FROM volunteer_hours WHERE id = $1", deletedHours, 0},
	} {
		var n int
		if err := db.Superuser.QueryRow(ctx, c.sql, c.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != c.want {
			t.Errorf("%s: %d left, want %d", c.what, n, c.want)
		}
	}
	if purged.Memberships != 2 {
		t.Errorf("memberships purged = %d, want 2", purged.Memberships)
	}
	for id, deleted := range membershipAges {
		var n int
		if err := db.Superuser.QueryRow(ctx,
			`SELECT (SELECT count(*) FROM person_memberships WHERE id = $1) + (SELECT count(*) FROM membership_terms WHERE membership_id = $1)
				+ (SELECT count(*) FROM membership_cancellations WHERE membership_id = $1)`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 3, false: 0}[deleted != nil && *deleted < 90*24*time.Hour]; n != want {
			t.Errorf("membership deleted %v ago: %d rows left, want %d", deleted, n, want)
		}
	}
	if purged.Activities != 2 {
		t.Errorf("activities purged = %d, want 2", purged.Activities)
	}
	for id, deleted := range activityAges {
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM activities WHERE id = $1", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1, false: 0}[deleted != nil && *deleted < 90*24*time.Hour]; n != want {
			t.Errorf("activity deleted %v ago: %d left, want %d", deleted, n, want)
		}
	}
	if purged.Tasks != 2 {
		t.Errorf("tasks purged = %d, want 2", purged.Tasks)
	}
	for id, deleted := range taskAges {
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM tasks WHERE id = $1", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1, false: 0}[deleted != nil && *deleted < 90*24*time.Hour]; n != want {
			t.Errorf("task deleted %v ago: %d left, want %d", deleted, n, want)
		}
	}
	if purged.Organisations != 1 {
		t.Errorf("organisations purged = %d, want 1", purged.Organisations)
	}
	for org, age := range orgs {
		var n int
		if err := db.Superuser.QueryRow(ctx,
			"SELECT (SELECT count(*) FROM organisations WHERE id = $1) + (SELECT count(*) FROM person_organisations WHERE organisation_id = $1)", org).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 0, false: 2}[age > 90*24*time.Hour]; n != want {
			t.Errorf("organisation deleted %v ago: %d rows left, want %d", age, n, want)
		}
	}
	// Tenant a's deleted post took its picture; tenant b's loose picture
	// of two days went; the rest stay, rows and files.
	for id, gone := range map[uuid.UUID]bool{f.a.media.ID: true, looseOld: true, f.b.media.ID: false, looseNew: false} {
		if exists := func() bool {
			var ok bool
			if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM social_media WHERE id = $1)", id).Scan(&ok); err != nil {
				t.Fatal(err)
			}
			return ok
		}(); exists == gone {
			t.Errorf("picture %s: still there = %v", id, exists)
		}
		if _, err := store.Get(ctx, pictureKeys[id]); errors.Is(err, files.ErrNotFound) != gone {
			t.Errorf("picture %s's file: %v", id, err)
		}
	}
	if purged.Pictures < 2 {
		t.Errorf("purged pictures = %d", purged.Pictures)
	}
	if purged.People < 1 || purged.AuditEvents < 1 || purged.Signups < 1 || purged.Conversations < 2 || purged.Posts < 1 || purged.Tenants < 2 {
		t.Errorf("purged = %+v", purged)
	}
	exists := func(sql string, id uuid.UUID) bool {
		var ok bool
		if err := db.Superuser.QueryRow(ctx, sql, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if exists("SELECT EXISTS (SELECT 1 FROM people WHERE id = $1)", f.a.person.ID) {
		t.Error("tenant a's person deleted 91 days ago is still there")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM cases WHERE id = $1)", f.a.caseRow.ID) {
		t.Error("tenant a's person's case is still there")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM people WHERE id = $1)", f.b.person.ID) {
		t.Error("tenant b's person deleted 89 days ago is gone")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM signup_submissions WHERE id = $1)", expired.ID) {
		t.Error("tenant a's expired request is still there")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM signup_submissions WHERE id = $1)", f.a.signup.ID) {
		t.Error("the request tenant a's purged person confirmed is still there")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM signup_submissions WHERE id = $1)", waiting.ID) {
		t.Error("tenant b's request within its 7 days is gone")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM signup_submissions WHERE id = $1)", f.b.signup.ID) {
		t.Error("tenant b's confirmed request is gone")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM social_threads WHERE id = $1)", f.a.thread.ID) ||
		exists("SELECT EXISTS (SELECT 1 FROM social_messages WHERE id = $1)", f.a.message.ID) {
		t.Error("the conversation of tenant a's purged person is still there")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM social_threads WHERE id = $1)", deletedThread) ||
		exists("SELECT EXISTS (SELECT 1 FROM social_messages WHERE thread_id = $1)", deletedThread) {
		t.Error("tenant b's deleted conversation is still there")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM social_threads WHERE id = $1)", f.b.thread.ID) {
		t.Error("tenant b's conversation is gone")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM social_posts WHERE id = $1)", f.a.post.ID) {
		t.Error("tenant a's post deleted 91 days ago is still there")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM social_posts WHERE id = $1)", f.b.post.ID) {
		t.Error("tenant b's post deleted 89 days ago is gone")
	}
	if exists("SELECT EXISTS (SELECT 1 FROM audit_log WHERE id = $1)", oldEvent) {
		t.Error("the three-year-old audit event is still there")
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM audit_log WHERE id = $1)", f.a.event.ID) {
		t.Error("a recent audit event is gone")
	}
	// The old import lost its file, in the database and in the store; the
	// new one kept both.
	if exists("SELECT file_key IS NOT NULL FROM imports WHERE id = $1", f.a.imported.ID) {
		t.Error("the old import kept its file")
	}
	if _, err := store.Get(ctx, oldKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old import's file: %v", err)
	}
	if !exists("SELECT file_key IS NOT NULL FROM imports WHERE id = $1", f.b.imported.ID) {
		t.Error("a new import lost its file")
	}
	if _, err := store.Get(ctx, newKey); err != nil {
		t.Errorf("the new import's file: %v", err)
	}
	// Tenant a has a record of the run.
	if !exists("SELECT EXISTS (SELECT 1 FROM audit_log WHERE entity_id = $1 AND action = 'retention.purged')", f.a.tenant.ID) {
		t.Error("no retention.purged event")
	}

	// A second run removes nothing more from these tenants.
	again, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	if again.Tenants < 2 {
		t.Errorf("second run = %+v", again)
	}
	if !exists("SELECT EXISTS (SELECT 1 FROM people WHERE id = $1)", f.b.person.ID) {
		t.Error("tenant b's person is gone after a second run")
	}
}

// newStore is a file store in a folder of the test's own.
func newStore(t *testing.T) files.Store {
	t.Helper()
	store, err := files.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// seedMembership adds a membership of a new type for the person, with one
// term and one cancellation, deleted at deletedAt if it is set.
func seedMembership(t *testing.T, tenantID, personID uuid.UUID, deletedAt *time.Time) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	var typeID, id uuid.UUID
	if err := db.Superuser.QueryRow(ctx, "INSERT INTO membership_types (tenant_id, name_en, term_months) VALUES ($1, 'Annual', 12) RETURNING id",
		tenantID).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO person_memberships (tenant_id, person_id, type_id, joined_on, ends_on, deleted_at)
		VALUES ($1, $2, $3, '2030-01-01', '2030-12-31', $4) RETURNING id`, tenantID, personID, typeID, deletedAt).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, `INSERT INTO membership_terms (tenant_id, membership_id, starts_on, ends_on, paid_by, note)
		VALUES ($1, $2, '2030-01-01', '2030-12-31', 'cash', 'Paid at the door')`, tenantID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, "INSERT INTO membership_cancellations (tenant_id, membership_id) VALUES ($1, $2)", tenantID, id); err != nil {
		t.Fatal(err)
	}
	return id
}
