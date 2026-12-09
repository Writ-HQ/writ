package payments

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// EventsKept is how long a worked event's row is kept; its payload is
// cleared as soon as it is worked.
const EventsKept = 30 * 24 * time.Hour

// ForgetPayersOf keeps the people's payments, which the workspace's books
// need, but forgets who made them: the person, and the name and address
// they gave Stripe. It runs in the purge (decision 0021), before the
// people go, and returns how many payments it changed.
func ForgetPayersOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := paymentsdb.New(tx)
	if _, err := q.ForgetSubscribersOf(ctx, personIDs); err != nil {
		return 0, err
	}
	return q.ForgetPayersOf(ctx, personIDs)
}

// PurgeWorkedEvents deletes events worked through before before.
func PurgeWorkedEvents(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return paymentsdb.New(tx).PurgeWorkedEvents(ctx, &before)
}

// MovePersonPayments makes one person's payments another's, inside tx,
// when the contacts module merges the two (a contacts.MergeHook).
func MovePersonPayments(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	q := paymentsdb.New(tx)
	from2, to2 := uuid.NullUUID{UUID: from, Valid: true}, uuid.NullUUID{UUID: to, Valid: true}
	if err := q.MovePersonSubscriptions(ctx, paymentsdb.MovePersonSubscriptionsParams{FromPerson: from2, ToPerson: to2}); err != nil {
		return err
	}
	return q.MovePersonPayments(ctx, paymentsdb.MovePersonPaymentsParams{FromPerson: from2, ToPerson: to2})
}
