package contacts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// ConsentMoment is a change to a person's consent as their timeline shows
// it (decision 0054): what changed, not the note.
type ConsentMoment struct {
	ID         uuid.UUID
	Channel    string
	Status     string
	Source     string
	RecordedBy *uuid.UUID
	At         time.Time
}

// ConsentTimeline returns up to limit of a person's consent changes,
// newest first, before (beforeAt, beforeID) when beforeAt is not nil,
// read inside tx (from database.WithTenant).
func ConsentTimeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]ConsentMoment, error) {
	rows, err := contactsdb.New(tx).ListTimelineConsent(ctx, contactsdb.ListTimelineConsentParams{
		PersonID: personID, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	out := make([]ConsentMoment, len(rows))
	for i, row := range rows {
		out[i] = ConsentMoment{ID: row.ID, Channel: row.Channel, Status: row.Status, Source: row.Source, At: row.OccurredAt}
		if row.RecordedBy.Valid {
			id := row.RecordedBy.UUID
			out[i].RecordedBy = &id
		}
	}
	return out, nil
}

// ConsentTimelineAt returns when one of the person's consent changes
// happened; ok is false when there is none.
func ConsentTimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = contactsdb.New(tx).TimelineConsentAt(ctx, contactsdb.TimelineConsentAtParams{ID: id, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}
