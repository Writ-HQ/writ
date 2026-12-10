package messaging

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Received is one mailing a person was sent or queued for, and what the
// provider reported about it.
type Received struct {
	ID             uuid.UUID
	MailingID      uuid.UUID
	Name           string
	SubjectEN      *string
	SubjectFR      *string
	Email          string
	Language       string
	Status         string
	SentAt         *time.Time
	DeliveredAt    *time.Time
	BouncedAt      *time.Time
	ComplainedAt   *time.Time
	OpenedAt       *time.Time
	ClickedAt      *time.Time
	UnsubscribedAt *time.Time
}

// SentTo returns one page of the mailings a person was sent, newest first,
// and the cursor for the next page, "" on the last (decision 0042).
// Owners, admins and staff (mailing.write).
func (s *Service) SentTo(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, cursor string, limit int) ([]Received, string, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var out []Received
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := messagingdb.New(tx).ListSentTo(ctx, messagingdb.ListSentToParams{
			PersonID: personID, After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		out = make([]Received, len(rows))
		for i, r := range rows {
			en, fr := r.SubjectEn, r.SubjectFr
			// The subject they got, or will: B in group b, or in the rest
			// when B won (decision 0061).
			if variant := r.Variant; (variant != nil && *variant == VariantB) || (variant == nil && r.Winner != nil && *r.Winner == VariantB) {
				en, fr = r.TestSubjectEn, r.TestSubjectFr
			}
			out[i] = Received{
				ID: r.ID, MailingID: r.MailingID, Name: r.Name, SubjectEN: en, SubjectFR: fr,
				Email: r.Email, Language: r.Language, Status: r.Status, SentAt: r.SentAt, DeliveredAt: r.DeliveredAt,
				BouncedAt: r.BouncedAt, ComplainedAt: r.ComplainedAt, OpenedAt: r.OpenedAt, ClickedAt: r.ClickedAt,
				UnsubscribedAt: r.UnsubscribedAt,
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing a person's mailings", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}
