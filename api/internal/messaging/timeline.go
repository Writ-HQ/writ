package messaging

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// Delivery is a mailing a person was sent, as their timeline shows it
// (decision 0054), with what the mail provider reported. Opens are never
// counted, so they are not here.
type Delivery struct {
	// ID is the recipient row's.
	ID                                                    uuid.UUID
	MailingID                                             uuid.UUID
	Name                                                  string
	At                                                    time.Time
	Delivered, Bounced, Complained, Clicked, Unsubscribed bool
}

// Timeline returns up to limit of the mailings a person was sent, newest
// first, before (beforeAt, beforeID) when beforeAt is not nil, read inside
// tx (from database.WithTenant). The caller checks that the role may see
// mailings.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]Delivery, error) {
	rows, err := messagingdb.New(tx).ListTimelineMailings(ctx, messagingdb.ListTimelineMailingsParams{
		PersonID: personID, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	out := make([]Delivery, len(rows))
	for i, r := range rows {
		out[i] = Delivery{
			ID: r.ID, MailingID: r.MailingID, Name: r.Name, At: r.SentAt,
			Delivered: r.DeliveredAt != nil, Bounced: r.BouncedAt != nil, Complained: r.ComplainedAt != nil,
			Clicked: r.ClickedAt != nil, Unsubscribed: r.UnsubscribedAt != nil,
		}
	}
	return out, nil
}

// TimelineAt returns when the person was sent one mailing; ok is false
// when they were not.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = messagingdb.New(tx).TimelineMailingAt(ctx, messagingdb.TimelineMailingAtParams{ID: id, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}
