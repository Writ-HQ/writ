package tasks

import (
	"context"
	"encoding/base64"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tasks/tasksdb"
)

// A cursor is the id of the last task on the previous page, encoded so
// that clients treat it as opaque.
func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}

// MovePersonTasks moves the tasks about one person to another, inside tx,
// when the contacts module merges the two (a contacts.MergeHook).
func MovePersonTasks(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	_, err := tasksdb.New(tx).MovePersonTasks(ctx, tasksdb.MovePersonTasksParams{FromPerson: uuid.NullUUID{UUID: from, Valid: true}, ToPerson: uuid.NullUUID{UUID: to, Valid: true}})
	return err
}

// UnassignMember takes a member who leaves or is removed off their open
// tasks, inside the removal's transaction (a tenants.OnMemberRemoved
// hook). Their done tasks keep who did them.
func UnassignMember(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	_, err := tasksdb.New(tx).UnassignUser(ctx, uuid.NullUUID{UUID: userID, Valid: true})
	return err
}

// PurgeTasksOf deletes for good the tasks about the people: their titles
// may name them. Only the purge tool calls it, inside database.WithPurge.
func PurgeTasksOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return tasksdb.New(tx).PurgeTasksOf(ctx, personIDs)
}

// PurgeDeletedTasks deletes for good the tasks deleted before a time.
// Only the purge tool calls it, inside database.WithPurge.
func PurgeDeletedTasks(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return tasksdb.New(tx).PurgeTasksDeletedBefore(ctx, &before)
}
