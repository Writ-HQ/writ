package petitions

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// PersonSignature is a signature linked to a person, as their access
// report shows it (decision 0068): counted, signed again, or taken off the
// count, with what they gave and the petition it is on.
type PersonSignature struct {
	ID              uuid.UUID
	PetitionID      uuid.UUID
	TitleEN         *string
	TitleFR         *string
	PetitionDeleted bool
	Status          string
	Language        string
	PostalCode      *string
	Comment         *string
	KeepInformed    bool
	SignedAt        time.Time
	RemovedAt       *time.Time
}

// SignaturesOf returns one page of the signatures linked to a person,
// newest first, and the cursor for the next page ("" for the last). A
// person the workspace does not have has none. Pending signatures are
// linked to no one until confirmed, so they are never listed.
func (s *Service) SignaturesOf(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, cursor string, limit int) ([]PersonSignature, string, error) {
	if err := allowed(m, tenants.PetitionRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	var out []PersonSignature
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		params := petitionsdb.SignaturesOfPersonParams{PersonID: someone(personID), PageSize: int32(limit + 1)} //nolint:gosec // a page size
		if after != uuid.Nil {
			ok, err := q.PersonSignatureExists(ctx, petitionsdb.PersonSignatureExistsParams{ID: after, PersonID: someone(personID)})
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
			params.AfterID = someone(after)
		}
		rows, err := q.SignaturesOfPerson(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]PersonSignature, len(rows))
		for i, r := range rows {
			out[i] = PersonSignature{
				ID: r.ID, PetitionID: r.PetitionID, TitleEN: r.TitleEn, TitleFR: r.TitleFr, PetitionDeleted: r.PetitionDeleted,
				Status: r.Status, Language: r.Language, PostalCode: r.PostalCode, Comment: r.Comment, KeepInformed: r.KeepInformed,
				SignedAt: *r.ConfirmedAt, RemovedAt: r.RemovedAt,
			}
		}
		return nil
	})
	return out, next, wrap("listing a person's signatures", err)
}
