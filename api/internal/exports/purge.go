package exports

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
)

// ExpireAll removes every file of the tenant's that is ready to download,
// as when a person is erased, and says how many. Only the purge tool
// calls it, inside database.WithPurge.
func ExpireAll(ctx context.Context, tx pgx.Tx) (int64, error) {
	return exportsdb.New(tx).ExpireAllExports(ctx)
}
