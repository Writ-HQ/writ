package cases

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// Milestone is a moment in one of a person's cases, as their timeline
// shows it (decision 0054): opened, closed or reopened.
type Milestone struct {
	// ID is the case event's.
	ID      uuid.UUID
	CaseID  uuid.UUID
	Number  int64
	Summary string
	// Kind is "opened", "closed" or "reopened".
	Kind  string
	Actor *Teammate
	At    time.Time
}

// Timeline returns up to limit milestones of a person's live cases, newest
// first, before (beforeAt, beforeID) when beforeAt is not nil, read inside
// tx (from database.WithTenant). The caller checks that the role may see
// cases.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]Milestone, error) {
	rows, err := casesdb.New(tx).ListTimelineMilestones(ctx, casesdb.ListTimelineMilestonesParams{
		PersonID: personID, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, row := range rows {
		if row.ActorID.Valid {
			ids = append(ids, row.ActorID.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Milestone, len(rows))
	for i, row := range rows {
		out[i] = Milestone{ID: row.ID, CaseID: row.CaseID, Number: row.Number, Summary: row.Summary, Kind: row.Milestone, At: row.CreatedAt}
		if row.ActorID.Valid {
			out[i].Actor = &Teammate{ID: row.ActorID.UUID, DisplayName: team[row.ActorID.UUID].DisplayName}
		}
	}
	return out, nil
}

// TimelineAt returns when a milestone of the person's live cases
// happened; ok is false when there is none.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = casesdb.New(tx).TimelineMilestoneAt(ctx, casesdb.TimelineMilestoneAtParams{ID: id, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}
