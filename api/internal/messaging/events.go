package messaging

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// EventKind is something the mail provider reports about a message.
type EventKind string

// The kinds.
const (
	EventDelivered  EventKind = "delivered"
	EventBounced    EventKind = "bounced"
	EventComplained EventKind = "complained"
	EventOpened     EventKind = "opened"
	EventClicked    EventKind = "clicked"
)

// Event is one report, matched to a recipient by the tags the message was
// sent with.
type Event struct {
	Kind        EventKind
	TenantID    uuid.UUID
	RecipientID uuid.UUID
	At          time.Time
	// Permanent is for a bounce: the address will never take mail. A
	// temporary bounce is ignored; the provider tries again itself.
	Permanent bool
}

// ApplyEvents records what the mail provider reported, each event in its
// own transaction, as Writ itself. The first event of each kind is kept
// for each recipient. A permanent bounce stops all email to that address
// in the tenant; a complaint does too, and withdraws the person's consent
// to email. An event for a recipient Writ does not know is skipped.
func ApplyEvents(ctx context.Context, db DB, events []Event) error {
	for _, e := range events {
		if e.TenantID == uuid.Nil || e.RecipientID == uuid.Nil {
			continue
		}
		if e.Kind == EventBounced && !e.Permanent {
			continue
		}
		at := e.At
		if at.IsZero() || at.After(time.Now()) {
			at = time.Now()
		}
		err := database.WithSystem(ctx, db, e.TenantID, func(tx pgx.Tx) error {
			q := messagingdb.New(tx)
			r, err := q.GetRecipientForUpdate(ctx, e.RecipientID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if _, err := q.RecordEvent(ctx, messagingdb.RecordEventParams{ID: r.ID, Kind: string(e.Kind), At: at}); err != nil {
				return err
			}
			switch e.Kind {
			case EventBounced:
				return q.Suppress(ctx, messagingdb.SuppressParams{AddressHash: addressHash(e.TenantID, r.Email), Reason: "bounced"})
			case EventComplained:
				if err := q.Suppress(ctx, messagingdb.SuppressParams{AddressHash: addressHash(e.TenantID, r.Email), Reason: "complained"}); err != nil {
					return err
				}
				_, err := contacts.OptOutOfEmail(ctx, tx, r.PersonID, contacts.SourceSpamComplaint, at)
				return err
			}
			return nil
		})
		if err != nil {
			return wrap("applying a mail event", err)
		}
	}
	return nil
}
