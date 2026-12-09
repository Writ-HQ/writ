package database_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tasks/tasksdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsTasks(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	seed := func(tenantID, personID, userID uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO tasks (tenant_id, title, person_id, assignee_id, due_on) VALUES ($1, 'Call back about the garden', $2, $3, current_date) RETURNING id",
			tenantID, personID, userID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := seed(f.a.tenant.ID, f.a.person.ID, f.a.user.ID), seed(f.b.tenant.ID, f.b.person.ID, f.b.user.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := tasksdb.New(tx)
		if _, err := q.GetTaskForUpdate(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's task: err = %v", err)
		}
		if ok, err := q.TaskExists(ctx, b); err != nil || ok {
			t.Errorf("tenant A finds tenant B's task: %v (%v)", ok, err)
		}
		rows, err := q.ListOpenTasks(ctx, tasksdb.ListOpenTasksParams{PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a {
			t.Errorf("tenant A's open tasks = %v, want only its own", rows)
		}
		due, err := q.CountDue(ctx, tasksdb.CountDueParams{Today: time.Now(), AssigneeID: uuid.NullUUID{UUID: f.b.user.ID, Valid: true}})
		if err != nil || due.Overdue+due.DueToday != 0 {
			t.Errorf("tenant A counts tenant B's tasks: %+v (%v)", due, err)
		}
		if n, err := q.DeleteTask(ctx, b); err != nil || n != 0 {
			t.Errorf("tenant A deleting tenant B's task: %d rows (%v)", n, err)
		}
		if n, err := q.UnassignUser(ctx, uuid.NullUUID{UUID: f.b.user.ID, Valid: true}); err != nil || n != 0 {
			t.Errorf("tenant A unassigning tenant B's tasks: %d rows (%v)", n, err)
		}
		if n, err := q.MovePersonTasks(ctx, tasksdb.MovePersonTasksParams{
			FromPerson: uuid.NullUUID{UUID: f.b.person.ID, Valid: true}, ToPerson: uuid.NullUUID{UUID: f.a.person.ID, Valid: true},
		}); err != nil || n != 0 {
			t.Errorf("tenant A moving tenant B's tasks: %d rows (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO tasks (tenant_id, title) VALUES ($1, 'x')", f.b.tenant.ID), insufficientPrivilege)
	// A tenant's task names only its own people.
	requireSQLState(t, inA(t, "INSERT INTO tasks (tenant_id, title, person_id) VALUES ($1, 'x', $2)", f.a.tenant.ID, f.b.person.ID), "23503")
	requireSQLState(t, inA(t, "UPDATE tasks SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM tasks"), insufficientPrivilege)

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE tasks SET title = ''",
		"UPDATE tasks SET title = ' padded'",
		"UPDATE tasks SET title = 'two' || chr(10) || 'lines'",
		"UPDATE tasks SET title = '" + strings.Repeat("a", 201) + "'",
		"UPDATE tasks SET notes = repeat('a', 5001)",
		"UPDATE tasks SET due_on = '1999-12-31'",
		"UPDATE tasks SET done_by = assignee_id, done_at = NULL",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	if err := inA(t, "UPDATE tasks SET notes = $1, done_at = now(), done_by = assignee_id", "Line one\nLine two"); err != nil {
		t.Errorf("notes over several lines, done: %v", err)
	}
}
