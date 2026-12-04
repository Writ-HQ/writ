package imports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/imports/importsdb"
)

// The purge tool's functions. They run only inside database.WithPurge.

// Committing reports whether one of the tenant's imports is being
// committed: a person erased now could be created again from its file.
func Committing(ctx context.Context, tx pgx.Tx) (bool, error) {
	return importsdb.New(tx).ImportBeingCommitted(ctx)
}

// ClearFiles forgets the file and preview of every import that last
// changed before a time, or of every import if before is nil, except one
// being committed. An import not yet committed becomes expired. It
// returns the files' keys: the caller deletes them from the store once
// the transaction has committed (decision 0032). Their number is how many
// imports it changed.
func ClearFiles(ctx context.Context, tx pgx.Tx, before *time.Time) ([]string, error) {
	q := importsdb.New(tx)
	expired, err := q.ExpireUnfinishedImports(ctx, before)
	if err != nil {
		return nil, err
	}
	cleared, err := q.ClearFinishedImports(ctx, before)
	return append(expired, cleared...), err
}
