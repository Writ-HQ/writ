package exports

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
)

// Facts are what another module may know about an export: how many people
// it held, which list, who asked and when. Never the file.
type Facts struct {
	ID          uuid.UUID
	PeopleCount *int32
	ListID      *uuid.UUID
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
}

// FindFacts returns an export's facts inside the caller's tenant
// transaction, and false when the tenant has no such export. The breaches
// module uses it for the export that leaked (decision 0070).
func FindFacts(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Facts, bool, error) {
	row, err := exportsdb.New(tx).GetExport(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Facts{}, false, nil
	}
	if err != nil {
		return Facts{}, false, err
	}
	f := Facts{ID: row.ID, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt}
	if row.PeopleCount.Valid {
		n := row.PeopleCount.Int32
		f.PeopleCount = &n
	}
	if row.ListID.Valid {
		l := row.ListID.UUID
		f.ListID = &l
	}
	return f, true, nil
}
