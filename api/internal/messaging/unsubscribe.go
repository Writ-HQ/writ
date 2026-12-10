package messaging

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// Unsubscription is what an unsubscribe link's page shows: who the email
// was from, in which language to say it, and whether the person has
// unsubscribed. It never says who the person is.
type Unsubscription struct {
	FromName     string
	Language     string
	Unsubscribed bool
}

// LookUpUnsubscribe says what an unsubscribe token is for, without
// changing anything. An unknown token is ErrNotFound.
func (s *Service) LookUpUnsubscribe(ctx context.Context, token string) (Unsubscription, error) {
	return s.unsubscribe(ctx, token, false)
}

// Unsubscribe withdraws the consent to email of the person a token was
// sent to, in the tenant that sent it, as the person themselves.
// Following the link again changes nothing more.
func (s *Service) Unsubscribe(ctx context.Context, token string) (Unsubscription, error) {
	return s.unsubscribe(ctx, token, true)
}

func (s *Service) unsubscribe(ctx context.Context, token string, apply bool) (Unsubscription, error) {
	hash := linktoken.Hash(token)
	if hash == nil {
		return Unsubscription{}, ErrNotFound
	}
	var tenantID, recipientID, sendID uuid.UUID
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.FindUnsubscribe(ctx, hash)
		if err == nil {
			tenantID, recipientID = row.TenantID, row.RecipientID
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// Not a mailing's: perhaps an automatic message's (decision 0051).
		auto, err := q.FindAutomaticUnsubscribe(ctx, hash)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		tenantID, sendID = auto.TenantID, auto.SendID
		return nil
	})
	if err != nil {
		return Unsubscription{}, wrap("finding an unsubscribe link", err)
	}
	if sendID != uuid.Nil {
		return s.unsubscribeAutomatic(ctx, tenantID, sendID, apply)
	}
	var out Unsubscription
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		r, err := q.GetRecipientForUpdate(ctx, recipientID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		settings, err := q.GetMailSettings(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		out = Unsubscription{FromName: settings.FromName, Language: r.Language, Unsubscribed: r.UnsubscribedAt != nil}
		if !apply || out.Unsubscribed {
			return nil
		}
		now := time.Now()
		if _, err := q.RecordEvent(ctx, messagingdb.RecordEventParams{ID: r.ID, Kind: "unsubscribed", At: now}); err != nil {
			return err
		}
		if added, err := contacts.OptOutOfEmail(ctx, tx, r.PersonID, contacts.SourceUnsubscribeLink, now); err != nil {
			return err
		} else if added {
			if err := s.publishOptOut(ctx, tx, r.PersonID); err != nil {
				return err
			}
		}
		out.Unsubscribed = true
		return nil
	})
	return out, wrap("unsubscribing", err)
}

// unsubscribeAutomatic is unsubscribe for a link in an automatic message.
func (s *Service) unsubscribeAutomatic(ctx context.Context, tenantID, sendID uuid.UUID, apply bool) (Unsubscription, error) {
	var out Unsubscription
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		r, err := q.GetAutomaticSendForUpdate(ctx, sendID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !r.PersonID.Valid {
			return ErrNotFound
		}
		settings, err := q.GetMailSettings(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		out = Unsubscription{FromName: settings.FromName, Language: r.Language, Unsubscribed: r.UnsubscribedAt != nil}
		if !apply || out.Unsubscribed {
			return nil
		}
		now := time.Now()
		if err := q.RecordAutomaticEvent(ctx, messagingdb.RecordAutomaticEventParams{ID: r.ID, Kind: "unsubscribed", At: now}); err != nil {
			return err
		}
		if added, err := contacts.OptOutOfEmail(ctx, tx, r.PersonID.UUID, contacts.SourceUnsubscribeLink, now); err != nil {
			return err
		} else if added {
			if err := s.publishOptOut(ctx, tx, r.PersonID.UUID); err != nil {
				return err
			}
		}
		out.Unsubscribed = true
		return nil
	})
	return out, wrap("unsubscribing", err)
}

// WithEvents publishes the opt-outs of people who follow an unsubscribe
// link, as consent.changed (decision 0059).
func (s *Service) WithEvents(p events.Publisher) *Service {
	s.events = p
	return s
}

func (s *Service) publishOptOut(ctx context.Context, tx pgx.Tx, personID uuid.UUID) error {
	return events.Publish(ctx, s.events, tx, events.Event{
		Type: events.ConsentChanged, PersonID: personID, Data: map[string]string{"channel": string(contacts.ChannelEmail)},
	})
}
