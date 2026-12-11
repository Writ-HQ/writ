package apikeys

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apikeys/apikeysdb"
)

// UsesKept is how long a key's per-day request counts are kept (decision
// 0056): a year shows how a key has been used without keeping a row per
// key per day for ever.
const UsesKept = 365 * 24 * time.Hour

// PurgeUses removes the per-day request counts older than UsesKept before
// now. It is for package purge (decision 0021), inside database.WithPurge.
// The counts hold ids only, so this is housekeeping, not erasure.
func PurgeUses(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	before := now.Add(-UsesKept).UTC()
	return apikeysdb.New(tx).PurgeUses(ctx, before)
}
