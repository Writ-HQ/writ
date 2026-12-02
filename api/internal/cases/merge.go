package cases

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// MovePersonCases moves every case of one person to another, inside tx,
// when the contacts module merges the two (a contacts.MergeHook). Each
// case moved records the change in its history.
func MovePersonCases(ctx context.Context, tx pgx.Tx, actor, from, to uuid.UUID) error {
	q := casesdb.New(tx)
	ids, err := q.MovePersonCases(ctx, casesdb.MovePersonCasesParams{FromPerson: from, ToPerson: to})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := recordEvent(ctx, q, id, actor, "changed", map[string]Change{
			"person_id": {From: from.String(), To: to.String()},
		}); err != nil {
			return err
		}
	}
	return nil
}
