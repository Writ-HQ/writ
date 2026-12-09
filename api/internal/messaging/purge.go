package messaging

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// PurgeRecipientsOf deletes the people's rows in every mailing's
// recipients, and the automatic messages sent to them (decision 0051),
// before the people themselves go. Only the purge tool calls it, inside
// database.WithPurge (decision 0021). The mailings' counts of recipients
// stay as they were.
func PurgeRecipientsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := messagingdb.New(tx)
	n, err := q.PurgeRecipientsOfPeople(ctx, personIDs)
	if err != nil {
		return n, err
	}
	m, err := q.PurgeAutomaticSendsOfPeople(ctx, personIDs)
	return n + m, err
}
