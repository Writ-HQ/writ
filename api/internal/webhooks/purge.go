package webhooks

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/webhooks/webhooksdb"
)

// Purge removes deliveries made more than DeliveriesKept before now, then
// endpoints removed that long ago that have none left. It is for package
// purge (decision 0021), inside database.WithPurge. Deliveries hold ids
// only, so this is housekeeping, not erasure.
func Purge(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	before := now.Add(-DeliveriesKept)
	q := webhooksdb.New(tx)
	n, err := q.PurgeDeliveries(ctx, before)
	if err != nil {
		return 0, err
	}
	if _, err := q.PurgeEndpoints(ctx, &before); err != nil {
		return 0, err
	}
	return n, nil
}
