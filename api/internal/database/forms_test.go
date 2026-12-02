package database_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
)

// formKey returns a random key of the form a signup form's link carries.
func formKey() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}

// seedForm adds d's signup form and a request through it that d's person
// confirmed. All fictional.
func seedForm(t *testing.T, d *tenantData) {
	t.Helper()
	ctx := t.Context()
	d.signupHash = make([]byte, 32)
	_, _ = rand.Read(d.signupHash)
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		var err error
		d.form, err = q.CreateForm(ctx, formsdb.CreateFormParams{
			PublicKey: formKey(), Name: "Newsletter", Status: "open", TitleEn: "Get our newsletter",
			TitleFr: "Recevez notre bulletin", TagIds: []uuid.UUID{}, CreatedBy: d.user.ID,
		})
		if err != nil {
			return fmt.Errorf("form: %w", err)
		}
		first, last, email := "Alex", "Okafor", "alex@example.test"
		pending, err := q.CreateSubmission(ctx, formsdb.CreateSubmissionParams{
			FormID: d.form.ID, Language: "fr", FirstName: &first, LastName: &last, Email: &email,
		})
		if err != nil {
			return fmt.Errorf("submission: %w", err)
		}
		if n, err := q.SetToken(ctx, formsdb.SetTokenParams{ID: pending.ID, TokenHash: d.signupHash}); err != nil || n != 1 {
			return fmt.Errorf("token: %d (%w)", n, err)
		}
		if err := q.Confirm(ctx, formsdb.ConfirmParams{ID: pending.ID, PersonID: uuid.NullUUID{UUID: d.person.ID, Valid: true}}); err != nil {
			return fmt.Errorf("confirming: %w", err)
		}
		d.signup, err = q.GetSubmissionForUpdate(ctx, pending.ID)
		return err
	})
	if err != nil {
		t.Fatalf("seeding a signup form: %v", err)
	}
}

// addPendingSignup adds a request through d's form, not yet confirmed.
func addPendingSignup(t *testing.T, d tenantData, email string) formsdb.SignupSubmission {
	t.Helper()
	var out formsdb.SignupSubmission
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		first, last := "Sam", ""
		var err error
		out, err = formsdb.New(tx).CreateSubmission(t.Context(), formsdb.CreateSubmissionParams{
			FormID: d.form.ID, Language: "en", FirstName: &first, LastName: &last, Email: &email,
		})
		return err
	})
	if err != nil {
		t.Fatalf("adding a request: %v", err)
	}
	return out
}

func TestTenantCannotReadOrWriteAnotherTenantsSignupForms(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		if _, err := q.GetAnyForm(ctx, f.b.form.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's form: err = %v", err)
		}
		if _, err := q.GetSubmissionForUpdate(ctx, f.b.signup.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's request: err = %v", err)
		}
		if n, err := q.SetToken(ctx, formsdb.SetTokenParams{ID: f.b.signup.ID, TokenHash: make([]byte, 32)}); err != nil || n != 0 {
			t.Errorf("tenant A setting tenant B's token: %d (%v)", n, err)
		}
		if n, err := q.DeleteForm(ctx, f.b.form.ID); err != nil || n != 0 {
			t.Errorf("tenant A deleting tenant B's form: %d (%v)", n, err)
		}
		stats, err := q.FormStats(ctx, []uuid.UUID{f.a.form.ID, f.b.form.ID})
		if err != nil || len(stats) != 1 || stats[0].FormID != f.a.form.ID {
			t.Errorf("stats = %+v (%v), want tenant A's form only", stats, err)
		}
		for _, sql := range []string{
			"UPDATE signup_forms SET name = 'Taken' WHERE tenant_id = $1",
			"UPDATE signup_submissions SET language = 'fr' WHERE tenant_id = $1",
		} {
			tag, err := tx.Exec(ctx, sql, f.b.tenant.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("%s: tenant A changed %d of tenant B's rows", sql, tag.RowsAffected())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO signup_forms (tenant_id, public_key, name, title_en, title_fr, created_by) VALUES ($1, $2, 'x', 'x', 'x', $3)",
		f.b.tenant.ID, formKey(), f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO signup_submissions (tenant_id, form_id, language, first_name, last_name, email, expires_at) VALUES ($1, $2, 'en', 'x', '', 'a@example.test', now())",
		f.b.tenant.ID, f.b.form.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE signup_forms SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	// Nothing is deleted by the application.
	for _, table := range []string{"signup_forms", "signup_submissions"} {
		requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()), insufficientPrivilege)
	}
	// A request names only this tenant's form and people.
	requireSQLState(t, inA(t, "INSERT INTO signup_submissions (tenant_id, form_id, language, first_name, last_name, email, expires_at) VALUES ($1, $2, 'en', 'x', '', 'a@example.test', now())",
		f.a.tenant.ID, f.b.form.ID), "23503")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET person_id = $1 WHERE id = $2", f.b.person.ID, f.a.signup.ID), "23503")
	// Limits the database keeps: the key's shape, a pending request has
	// its details, a confirmed one has none and names the person, and a
	// title is one line.
	requireSQLState(t, inA(t, "UPDATE signup_forms SET public_key = 'UPPER-case' WHERE id = $1", f.a.form.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE signup_forms SET public_key = $1 WHERE id = $2", f.b.form.PublicKey, f.a.form.ID), "23505")
	requireSQLState(t, inA(t, "UPDATE signup_forms SET title_fr = 'Ligne' || chr(10) || 'deux' WHERE id = $1", f.a.form.ID), "23514")
	pending := addPendingSignup(t, f.a, "sam@example.test")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET email = NULL WHERE id = $1", pending.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET status = 'confirmed' WHERE id = $1", pending.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET token_hash = '\\x00'::bytea WHERE id = $1", pending.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET email = 'a@example.test' WHERE id = $1", f.a.signup.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE signup_submissions SET person_id = NULL WHERE id = $1", f.a.signup.ID), "23514")
}

func TestSignupLookupsAreLockedDown(t *testing.T) {
	ctx := t.Context()
	for _, fn := range []string{"public.find_signup_form(text)", "public.find_signup(bytea)"} {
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
	// A closed form and a deleted one are not found.
	var closed, deleted formsdb.SignupForm
	err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		var err error
		for _, out := range []*formsdb.SignupForm{&closed, &deleted} {
			if *out, err = q.CreateForm(ctx, formsdb.CreateFormParams{
				PublicKey: formKey(), Name: "Other", Status: "closed", TitleEn: "Other", TitleFr: "Autre",
				TagIds: []uuid.UUID{}, CreatedBy: f.b.user.ID,
			}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE signup_forms SET status = 'open', deleted_at = now() WHERE id = $1", deleted.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// With no tenant, each function finds exactly the one form or request
	// it is given, and nothing for anything else.
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		form, err := q.FindForm(ctx, f.b.form.PublicKey)
		if err != nil {
			return err
		}
		if form.TenantID != f.b.tenant.ID || form.FormID != f.b.form.ID {
			t.Errorf("found %+v, want tenant B's form", form)
		}
		for _, key := range []string{closed.PublicKey, deleted.PublicKey, formKey(), "", "%", "ABCDEFGHJKMN", f.b.form.PublicKey + "x"} {
			if _, err := q.FindForm(ctx, key); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindForm(%q) err = %v, want no rows", key, err)
			}
		}
		sub, err := q.FindSubmission(ctx, f.b.signupHash)
		if err != nil {
			return err
		}
		if sub.TenantID != f.b.tenant.ID || sub.SubmissionID != f.b.signup.ID {
			t.Errorf("found %+v, want tenant B's request", sub)
		}
		other := make([]byte, 32)
		_, _ = rand.Read(other)
		for _, hash := range [][]byte{other, f.b.signupHash[:31], nil} {
			if _, err := q.FindSubmission(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindSubmission(%x) err = %v, want no rows", hash, err)
			}
		}
		// The settings they use are cleared again, and writ_app sees
		// nothing by setting them itself.
		for _, name := range []string{"app.signup_form_key", "app.signup_token_hash"} {
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting($1, true)", name).Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("%s is left as %q", name, setting)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.signup_form_key', $1, true), set_config('app.signup_token_hash', encode($2::bytea, 'hex'), true)",
			f.b.form.PublicKey, f.b.signupHash); err != nil {
			return err
		}
		rows := visibleRows(t, tx)
		if rows["signup_forms"] != 0 || rows["signup_submissions"] != 0 {
			t.Errorf("writ_app sees %d forms and %d requests by setting the lookup settings itself",
				rows["signup_forms"], rows["signup_submissions"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Inside tenant A, tenant B's key is still found (it is how a page is
	// shown), but only its ids: the row itself stays hidden.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		form, err := q.FindForm(ctx, f.b.form.PublicKey)
		if err != nil || form.FormID != f.b.form.ID {
			t.Errorf("found %+v (%v)", form, err)
		}
		if _, err := q.GetAnyForm(ctx, form.FormID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading the found form: err = %v", err)
		}
		sub, err := q.FindSubmission(ctx, f.b.signupHash)
		if err != nil || sub.SubmissionID != f.b.signup.ID {
			t.Errorf("found %+v (%v)", sub, err)
		}
		if _, err := q.GetSubmissionForUpdate(ctx, sub.SubmissionID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading the found request: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
