package cases

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// PersonOf returns the person of a live case, read inside tx (from
// database.WithTenant or WithSystem), and false for a case deleted or
// unknown. One-to-one email (package mailboxes) checks with it that the
// case it is about is the person's.
func PersonOf(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (uuid.UUID, bool, error) {
	row, err := casesdb.New(tx).GetCase(ctx, caseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("cases: reading a case: %w", err)
	}
	return row.PersonID, true, nil
}

// RecordEmailSent adds an email someone sent from their own mailbox about
// a case to its history (action email_sent, with the activity that holds
// it), inside that send's transaction. A case deleted since is left as it
// is.
func RecordEmailSent(ctx context.Context, tx pgx.Tx, caseID, actor, activityID uuid.UUID) error {
	q := casesdb.New(tx)
	if _, err := q.GetCaseForUpdate(ctx, caseID); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("cases: reading a case: %w", err)
	}
	return recordEvent(ctx, q, caseID, actor, "email_sent", map[string]Change{"activity_id": {To: activityID}})
}
