package cases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// QuietCase is a case that has gone quiet, and who it is assigned to.
type QuietCase struct {
	ID         uuid.UUID
	Number     int64
	AssigneeID uuid.UUID
	// QuietSince is when something last happened on it.
	QuietSince time.Time
}

// QuietAssignedCases returns the tenant's cases that are not closed, are
// assigned, and went quiet in the last week (nothing has happened for
// QuietDays, but something did within QuietDays + 7), oldest first, at
// most 1,000. It is for package messaging's reminder (decision 0051),
// inside tx for the tenant. It reads no person and no case text.
func QuietAssignedCases(ctx context.Context, tx pgx.Tx) ([]QuietCase, error) {
	rows, err := casesdb.New(tx).ListQuietAssignedCases(ctx, QuietDays)
	if err != nil {
		return nil, fmt.Errorf("cases: finding quiet cases: %w", err)
	}
	out := make([]QuietCase, len(rows))
	for i, r := range rows {
		out[i] = QuietCase{ID: r.ID, Number: int64(r.Number), AssigneeID: r.AssigneeID, QuietSince: r.LastActivityAt}
	}
	return out, nil
}
