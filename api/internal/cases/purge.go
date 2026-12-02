package cases

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// The purge tool's functions. They delete for good and run only inside
// database.WithPurge.

// PurgeCasesOf deletes the people's cases, with their notes and history,
// and says how many cases.
func PurgeCasesOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	ids, err := casesdb.New(tx).PurgeCaseIDsOfPeople(ctx, personIDs)
	if err != nil {
		return 0, err
	}
	return purgeCases(ctx, tx, ids)
}

// PurgeDeletedCases deletes the cases deleted before a time, with their
// notes and history, and says how many.
func PurgeDeletedCases(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	ids, err := casesdb.New(tx).PurgeCaseIDsDeletedBefore(ctx, &before)
	if err != nil {
		return 0, err
	}
	return purgeCases(ctx, tx, ids)
}

func purgeCases(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	q := casesdb.New(tx)
	if _, err := q.PurgeCaseEvents(ctx, ids); err != nil {
		return 0, err
	}
	if _, err := q.PurgeCaseNotes(ctx, ids); err != nil {
		return 0, err
	}
	return q.PurgeCases(ctx, ids)
}
