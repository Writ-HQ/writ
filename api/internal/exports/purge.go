package exports

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
)

// ExpireAll makes every export of the tenant's that is ready to download
// forget its file, as when a person is erased, and returns the files'
// keys for the caller to delete from the store once the transaction has
// committed. Only the purge tool calls it, inside database.WithPurge.
func ExpireAll(ctx context.Context, tx pgx.Tx) ([]string, error) {
	return exportsdb.New(tx).ExpireAllExports(ctx)
}
