package database_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsMailTemplates(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	subject, body := "Monthly update", "News from the office."
	create := func(t *testing.T, d tenantData) messagingdb.MailTemplate {
		t.Helper()
		var tpl messagingdb.MailTemplate
		err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
			var err error
			tpl, err = messagingdb.New(tx).CreateTemplate(ctx, messagingdb.CreateTemplateParams{
				Name: "Monthly update", SubjectEn: &subject, BodyEn: &body, CreatedBy: d.user.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("seeding a template: %v", err)
		}
		return tpl
	}
	a, b := create(t, f.a), create(t, f.b)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		if _, err := q.GetTemplate(ctx, b.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's template: err = %v", err)
		}
		list, err := q.ListTemplates(ctx, messagingdb.ListTemplatesParams{PageSize: 10})
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != a.ID {
			t.Errorf("tenant A lists %d templates, want only its own", len(list))
		}
		if n, err := q.DeleteTemplate(ctx, b.ID); err != nil || n != 0 {
			t.Errorf("tenant A deleting tenant B's template: %d rows (%v)", n, err)
		}
		tag, err := tx.Exec(ctx, "UPDATE mail_templates SET name = 'Taken' WHERE tenant_id = $1", f.b.tenant.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's templates", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO mail_templates (tenant_id, name, subject_en, body_en, created_by, updated_by) VALUES ($1, 'x', 's', 'b', $2, $2)",
		f.b.tenant.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE mail_templates SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	// Nothing is deleted by the application: deleting sets deleted_at.
	requireSQLState(t, inA(t, "DELETE FROM mail_templates"), insufficientPrivilege)
	// A template has text in at least one language, and each language whole.
	requireSQLState(t, inA(t, "UPDATE mail_templates SET subject_en = NULL, body_en = NULL WHERE id = $1", a.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mail_templates SET body_en = NULL WHERE id = $1", a.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mail_templates SET subject_en = 'Line' || chr(10) || 'break' WHERE id = $1", a.ID), "23514")
}
