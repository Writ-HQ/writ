package cases

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// MapFilter is which cases the map's cases layer counts (decision 0075).
// Closed cases never count; each other field is ignored when empty.
type MapFilter struct {
	Status     Status
	TopicID    *uuid.UUID
	AssigneeID *uuid.UUID
}

// PeopleWithCases returns the people with a case the filter matches, at
// most limit; more says there were more. tx must come from
// database.WithTenant.
func PeopleWithCases(ctx context.Context, tx pgx.Tx, f MapFilter, limit int) (people []uuid.UUID, more bool, err error) {
	if f.Status == StatusClosed {
		return []uuid.UUID{}, false, nil
	}
	p := casesdb.PeopleWithLiveCasesParams{MaxPeople: int32(limit + 1)} //nolint:gosec // a small constant
	if f.Status != "" {
		status := string(f.Status)
		p.Status = &status
	}
	if f.TopicID != nil {
		p.TopicID = uuid.NullUUID{UUID: *f.TopicID, Valid: true}
	}
	if f.AssigneeID != nil {
		p.AssigneeID = uuid.NullUUID{UUID: *f.AssigneeID, Valid: true}
	}
	people, err = casesdb.New(tx).PeopleWithLiveCases(ctx, p)
	if err != nil {
		return nil, false, fmt.Errorf("cases: people with cases: %w", err)
	}
	if people == nil {
		people = []uuid.UUID{}
	}
	if len(people) > limit {
		people, more = people[:limit], true
	}
	return people, more, nil
}
