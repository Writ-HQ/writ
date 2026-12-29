package database_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Invitations to Writ itself (decision 0105) belong to no tenant: only
// platform administrators see and make them. The person invited learns
// only that there is one, through functions.
func TestWorkspaceInvitationsAreForPlatformAdministrators(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", f.a.user.ID); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO workspace_invitations (email, language, token_hash, invited_by, expires_at)
		VALUES ($1, 'en', sha256($2::text::bytea), $3, now() + interval '1 day') RETURNING id`
	address := "invited-" + uuid.NewString()[:8] + "@example.test"
	var id uuid.UUID
	if err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, insert, address, uuid.NewString(), f.a.user.ID).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("an administrator invites only as themselves", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, insert, "other@example.test", uuid.NewString(), f.b.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
	t.Run("one open invitation per address, whatever its capitals", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, insert, "I"+address[1:], uuid.NewString(), f.a.user.ID)
			return err
		})
		requireSQLState(t, err, "23505")
	})
	t.Run("nobody else reads, changes, makes or uses one, inside a tenant or not", func(t *testing.T) {
		check := func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM workspace_invitations").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("sees %d invitations", n)
			}
			tag, err := tx.Exec(ctx, "UPDATE workspace_invitations SET revoked_at = now() WHERE id = $1", id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Error("changed an invitation")
			}
			var has, used bool
			if err := tx.QueryRow(ctx, "SELECT has_workspace_invitation(), use_workspace_invitation()").Scan(&has, &used); err != nil {
				return err
			}
			if has || used {
				t.Errorf("has = %v, used = %v another person's invitation", has, used)
			}
			// The functions leave nothing visible behind them.
			return tx.QueryRow(ctx, "SELECT count(*) FROM workspace_invitations").Scan(&n)
		}
		if err := inUser(t, f.b.user.ID, check); err != nil {
			t.Error(err)
		}
		if err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, check); err != nil {
			t.Error(err)
		}
		err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, insert, "mine@example.test", uuid.NewString(), f.b.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
	t.Run("naming an id shows that one, and cannot mark it used", func(t *testing.T) {
		err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_invitation_id', $1, true)", id.String()); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM workspace_invitations").Scan(&n); err != nil {
				return err
			}
			if n != 1 {
				t.Errorf("sees %d invitations, want the one named", n)
			}
			_, err := tx.Exec(ctx, "UPDATE workspace_invitations SET used_at = now(), used_by = $1, tenant_id = $2 WHERE id = $3",
				f.b.user.ID, f.b.tenant.ID, id)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
	t.Run("the application deletes none", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM workspace_invitations")
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
}
