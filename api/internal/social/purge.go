package social

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// PurgeThreadsOf removes for good the conversations and comment threads
// linked to these people, with their messages and comments, and returns
// how many threads. With a linked comment thread go the same commenter's
// other comment threads on that account (decision 0035): their comments
// on other posts, which nobody linked. Only the purge tool calls it,
// inside database.WithPurge, before the people themselves are removed.
func PurgeThreadsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := socialdb.New(tx)
	if _, err := q.PurgeMessagesOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	if _, err := q.PurgeCommentsOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	return q.PurgeThreadsOfPeople(ctx, personIDs)
}

// PurgeDeletedThreads removes for good the conversations and comment
// threads deleted before the time given, with their messages and
// comments.
func PurgeDeletedThreads(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	q := socialdb.New(tx)
	if _, err := q.PurgeMessagesOfDeletedThreads(ctx, &before); err != nil {
		return 0, err
	}
	if _, err := q.PurgeCommentsOfDeletedThreads(ctx, &before); err != nil {
		return 0, err
	}
	return q.PurgeDeletedThreads(ctx, &before)
}

// MovePersonThreads links one person's conversations and comment threads
// to another, inside
// tx, when the contacts module merges the two (a contacts.MergeHook).
func MovePersonThreads(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	return socialdb.New(tx).MoveThreads(ctx, socialdb.MoveThreadsParams{
		FromPerson: uuid.NullUUID{UUID: from, Valid: true}, ToPerson: uuid.NullUUID{UUID: to, Valid: true},
	})
}
