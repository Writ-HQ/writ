package billing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
)

// EventsKept is how long a worked event's row is kept; its payload is
// cleared as soon as it is worked.
const EventsKept = 30 * 24 * time.Hour

// PurgeWorkedEvents deletes events worked through before before, in the
// retention purge (decision 0021).
func PurgeWorkedEvents(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return billingdb.New(tx).PurgeWorkedEvents(ctx, &before)
}
