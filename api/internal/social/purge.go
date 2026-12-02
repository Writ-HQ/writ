package social

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// PurgeThreadsOf removes for good the conversations linked to these
// people, with their messages, and returns how many conversations. Only
// the purge tool calls it, inside database.WithPurge, before the people
// themselves are removed.
func PurgeThreadsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := socialdb.New(tx)
	if _, err := q.PurgeMessagesOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	return q.PurgeThreadsOfPeople(ctx, personIDs)
}

// PurgeDeletedThreads removes for good the conversations deleted before
// the time given, with their messages.
func PurgeDeletedThreads(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	q := socialdb.New(tx)
	if _, err := q.PurgeMessagesOfDeletedThreads(ctx, &before); err != nil {
		return 0, err
	}
	return q.PurgeDeletedThreads(ctx, &before)
}

// MovePersonThreads links one person's conversations to another, inside
// tx, when the contacts module merges the two (a contacts.MergeHook).
func MovePersonThreads(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	return socialdb.New(tx).MoveThreads(ctx, socialdb.MoveThreadsParams{
		FromPerson: uuid.NullUUID{UUID: from, Valid: true}, ToPerson: uuid.NullUUID{UUID: to, Valid: true},
	})
}
