package database_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// find_invitation reads across tenants, for someone with no account yet:
// it finds only the pending invitation whose token it is given.
func TestInvitationLookupIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.find_invitation(bytea)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v", owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	f := newFixture(t)
	inv, hash := addInvitation(t, f.b, "lookup-"+randomSuffix()+"@example.test", "staff")
	gone, goneHash := addInvitation(t, f.b, "gone-"+randomSuffix()+"@example.test", "staff")
	if _, err := db.Superuser.Exec(ctx, "UPDATE invitations SET revoked_at = now() WHERE id = $1", gone.ID); err != nil {
		t.Fatal(err)
	}
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		found, err := q.FindInvitationByToken(ctx, hash)
		if err != nil {
			return err
		}
		if found.TenantID != f.b.tenant.ID || found.InvitationID != inv.ID {
			t.Errorf("found %+v, want tenant B's invitation", found)
		}
		for _, h := range [][]byte{goneHash, make([]byte, 32), hash[:31], {}, nil} {
			if _, err := q.FindInvitationByToken(ctx, h); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("found something for %x: %v", h, err)
			}
		}
		// Nothing can be read after it, even by writ_app setting the value
		// the policy reads.
		if _, err := tx.Exec(ctx, "SELECT set_config('app.invitation_token_hash', encode($1, 'hex'), true)", hash); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM invitations").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("writ_app reads %d invitations with no tenant", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// In another tenant, it is nobody's.
	err = database.WithSystem(ctx, db.App, f.a.tenant.ID, func(tx pgx.Tx) error {
		to, err := tenantsdb.New(tx).InvitationIsTo(ctx, tenantsdb.InvitationIsToParams{ID: inv.ID, Email: inv.Email})
		if to {
			t.Error("tenant A was told of tenant B's invitation")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
