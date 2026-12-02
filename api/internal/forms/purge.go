package forms

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
)

// The functions in this file are for package purge (decision 0021), inside
// database.WithPurge.

// PurgeSubmissionsOf removes the requests that added or found these
// people, before the people themselves go.
func PurgeSubmissionsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return formsdb.New(tx).PurgeSubmissionsOfPeople(ctx, personIDs)
}

// PurgeUnconfirmed removes requests never confirmed whose link expired
// before the time given. They hold what a stranger typed and nothing else.
func PurgeUnconfirmed(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return formsdb.New(tx).PurgeUnconfirmed(ctx, before)
}
