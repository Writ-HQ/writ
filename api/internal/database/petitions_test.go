package database_test

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
)

// petitionSeed is one of everything the petitions module keeps, in one
// tenant.
type petitionSeed struct {
	petitionID, signatureID, pendingID uuid.UUID
	key                                string
	pendingHash                        []byte
}

// seedPetitions adds, as the superuser, an open petition with the
// person's confirmed signature and a stranger's waiting to be confirmed.
func seedPetitions(t *testing.T, tenantID, personID uuid.UUID) petitionSeed {
	t.Helper()
	ctx := t.Context()
	var s petitionSeed
	s.key = shiftKey()
	sum := sha256.Sum256([]byte(uuid.NewString()))
	s.pendingHash = sum[:]
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO petitions (tenant_id, title_en, statement_en, status, opened_at, public_key, ask_postal_code)
		VALUES ($1, 'Keep the library open', 'We ask the council to keep it open.', 'open', now(), $2, true) RETURNING id`,
		tenantID, s.key).Scan(&s.petitionID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, postal_code, confirmed_at)
		VALUES ($1, $2, $3, 'confirmed', 'en', 'K1A 0B1', now()) RETURNING id`, tenantID, s.petitionID, personID).Scan(&s.signatureID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx,
		`INSERT INTO petition_signatures (tenant_id, petition_id, status, language, first_name, last_name, email, token_hash, expires_at)
		VALUES ($1, $2, 'pending', 'fr', 'Robin', 'Example', 'robin@example.test', $3, now() + interval '7 days') RETURNING id`,
		tenantID, s.petitionID, s.pendingHash).Scan(&s.pendingID); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTenantCannotReadOrWriteAnotherTenantsPetitions(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := seedPetitions(t, f.a.tenant.ID, f.a.person.ID), seedPetitions(t, f.b.tenant.ID, f.b.person.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	bPerson := uuid.NullUUID{UUID: f.b.person.ID, Valid: true}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		list, err := q.ListPetitions(ctx, petitionsdb.ListPetitionsParams{Now: new(time.Now()), PageSize: 10})
		if err != nil || len(list) != 1 || list[0].ID != a.petitionID || list[0].Signatures != 1 {
			t.Errorf("tenant A's petitions = %v (%v), want only its own with one signature", list, err)
		}
		if _, err := q.GetPetition(ctx, b.petitionID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's petition: err = %v", err)
		}
		if _, err := q.GetAnyPetition(ctx, b.petitionID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's petition, deleted or not: err = %v", err)
		}
		if ok, err := q.PetitionExists(ctx, b.petitionID); err != nil || ok {
			t.Errorf("tenant A sees tenant B's petition exists: %v (%v)", ok, err)
		}
		if got, err := q.ListSignatures(ctx, petitionsdb.ListSignaturesParams{PetitionID: b.petitionID, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's signatures: %v (%v)", got, err)
		}
		if _, err := q.GetAnySignatureForUpdate(ctx, b.pendingID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's pending signature: err = %v", err)
		}
		if signed, err := q.HasSigned(ctx, petitionsdb.HasSignedParams{PetitionID: b.petitionID, PersonID: bPerson}); err != nil || signed {
			t.Errorf("tenant A sees tenant B's person signed: %v (%v)", signed, err)
		}
		if got, err := q.SignaturesOfPersonForUpdate(ctx, bPerson); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's signatures: %v (%v)", got, err)
		}
		if got, err := q.Timeline(ctx, petitionsdb.TimelineParams{PersonID: bPerson, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's timeline: %v (%v)", got, err)
		}
		// Writes that name tenant B's rows change nothing.
		if err := q.DeletePetition(ctx, b.petitionID); err != nil {
			return err
		}
		if err := q.ClosePetition(ctx, b.petitionID); err != nil {
			return err
		}
		if n, err := q.RemoveSignature(ctx, petitionsdb.RemoveSignatureParams{ID: b.signatureID, PetitionID: b.petitionID}); err != nil || n != 0 {
			t.Errorf("tenant A removed %d of tenant B's signatures (%v)", n, err)
		}
		if err := q.MoveSignature(ctx, petitionsdb.MoveSignatureParams{ID: b.signatureID, PersonID: uuid.NullUUID{UUID: f.a.person.ID, Valid: true}}); err != nil {
			return err
		}
		if n, err := q.SetPendingToken(ctx, petitionsdb.SetPendingTokenParams{ID: b.pendingID, TokenHash: a.pendingHash}); err != nil || n != 0 {
			t.Errorf("tenant A set the token on %d of tenant B's signatures (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var status, signatureStatus string
	var deleted bool
	var signer uuid.UUID
	if err := db.Superuser.QueryRow(ctx, `SELECT
		(SELECT status FROM petitions WHERE id = $1), (SELECT deleted_at IS NOT NULL FROM petitions WHERE id = $1),
		(SELECT status FROM petition_signatures WHERE id = $2), (SELECT person_id FROM petition_signatures WHERE id = $2)`,
		b.petitionID, b.signatureID).Scan(&status, &deleted, &signatureStatus, &signer); err != nil {
		t.Fatal(err)
	}
	if status != "open" || deleted || signatureStatus != "confirmed" || signer != f.b.person.ID {
		t.Errorf("tenant A changed tenant B's petition: status %s, deleted %v, signature %s of %v", status, deleted, signatureStatus, signer)
	}

	requireSQLState(t, inA(t, "INSERT INTO petitions (tenant_id, title_en, public_key) VALUES ($1, 'x', $2)", f.b.tenant.ID, shiftKey()),
		insufficientPrivilege)
	// A tenant's signatures name only its own petitions and people.
	requireSQLState(t, inA(t, `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, confirmed_at)
		VALUES ($1, $2, $3, 'confirmed', 'en', now())`, f.a.tenant.ID, b.petitionID, f.a.person.ID), "23503")
	requireSQLState(t, inA(t, `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, confirmed_at)
		VALUES ($1, $2, $3, 'duplicate', 'en', now())`, f.a.tenant.ID, a.petitionID, f.b.person.ID), "23503")
	for _, table := range []string{"petitions", "petition_signatures"} {
		requireSQLState(t, inA(t, "UPDATE "+table+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE petitions SET title_en = NULL",
		"UPDATE petitions SET goal = 0",
		"UPDATE petitions SET status = 'paused'",
		"UPDATE petitions SET public_key = 'UPPER-case'",
		"UPDATE petitions SET addressed_to = E'Town\ncouncil'",
		"UPDATE petition_signatures SET email = NULL WHERE status = 'pending'",
		"UPDATE petition_signatures SET person_id = NULL WHERE status = 'confirmed'",
		"UPDATE petition_signatures SET email = 'a@example.test' WHERE status = 'confirmed'",
		"UPDATE petition_signatures SET postal_code = 'k1a 0b1' WHERE status = 'confirmed'",
		"UPDATE petition_signatures SET status = 'removed', removed_at = now() WHERE status = 'confirmed'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	// One counted signature per person on a petition.
	requireSQLState(t, inA(t, `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, confirmed_at)
		VALUES ($1, $2, $3, 'confirmed', 'en', now())`, f.a.tenant.ID, a.petitionID, f.a.person.ID), "23505")
	requireSQLState(t, inA(t, "UPDATE petitions SET public_key = $1", b.key), "23505")
}

func TestPetitionLookupsAreLockedDown(t *testing.T) {
	ctx := t.Context()
	for _, fn := range []string{"public.find_petition(text)", "public.find_petition_signature(bytea)"} {
		var owner string
		var securityDefiner, appCanExecute, publicCanExecute bool
		var config []string
		err := db.Superuser.QueryRow(ctx, `
			SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
			       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
			       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
			FROM pg_proc p
			WHERE p.oid = $1::regprocedure`, fn,
		).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
		if err != nil {
			t.Fatal(err)
		}
		if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
			t.Errorf("%s: owner=%s security definer=%v writ_app execute=%v public execute=%v",
				fn, owner, securityDefiner, appCanExecute, publicCanExecute)
		}
		if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
			t.Errorf("%s: function settings = %v, want a fixed search_path", fn, config)
		}
	}

	f := newFixture(t)
	b := seedPetitions(t, f.b.tenant.ID, f.b.person.ID)
	// A draft, a closed petition and a deleted one are not found.
	draft, closed, deleted := shiftKey(), shiftKey(), shiftKey()
	for _, p := range []struct {
		key, status string
		deleted     bool
	}{{draft, "draft", false}, {closed, "closed", false}, {deleted, "open", true}} {
		if _, err := db.Superuser.Exec(ctx, `INSERT INTO petitions (tenant_id, title_en, status, public_key, deleted_at)
			VALUES ($1, 'Other', $2, $3, CASE WHEN $4 THEN now() END)`, f.b.tenant.ID, p.status, p.key, p.deleted); err != nil {
			t.Fatal(err)
		}
	}

	// With no tenant, each function finds exactly the one petition or
	// signature it is given, and nothing for anything else.
	err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		found, err := q.FindPublicPetition(ctx, b.key)
		if err != nil {
			return err
		}
		if found.TenantID != f.b.tenant.ID || found.PetitionID != b.petitionID {
			t.Errorf("found %+v, want tenant B's petition", found)
		}
		for _, key := range []string{draft, closed, deleted, shiftKey(), "", "%", "ABCDEFGHJKMN", b.key + "x"} {
			if _, err := q.FindPublicPetition(ctx, key); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindPublicPetition(%q) err = %v, want no rows", key, err)
			}
		}
		sig, err := q.FindSignatureByToken(ctx, b.pendingHash)
		if err != nil {
			return err
		}
		if sig.TenantID != f.b.tenant.ID || sig.SignatureID != b.pendingID {
			t.Errorf("found %+v, want tenant B's signature", sig)
		}
		other := make([]byte, 32)
		_, _ = rand.Read(other)
		for _, hash := range [][]byte{other, b.pendingHash[:31], nil} {
			if _, err := q.FindSignatureByToken(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindSignatureByToken(%x) err = %v, want no rows", hash, err)
			}
		}
		// The settings they use are cleared again, and writ_app sees
		// nothing by setting them itself.
		for _, name := range []string{"app.petition_key", "app.petition_signature_token_hash"} {
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting($1, true)", name).Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("%s is left as %q", name, setting)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.petition_key', $1, true), set_config('app.petition_signature_token_hash', encode($2::bytea, 'hex'), true)",
			b.key, b.pendingHash); err != nil {
			return err
		}
		rows := visibleRows(t, tx)
		if rows["petitions"] != 0 || rows["petition_signatures"] != 0 {
			t.Errorf("writ_app sees %d petitions and %d signatures by setting the lookup settings itself", rows["petitions"], rows["petition_signatures"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
