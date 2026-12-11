package petitions

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
)

// MovePersonPetitions moves one person's signatures to another, inside
// tx, when the contacts module merges the two (a contacts.MergeHook).
// Where both signed the same petition, the kept person's signature stays
// and the other becomes a duplicate, so no one counts twice.
func MovePersonPetitions(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	q := petitionsdb.New(tx)
	keeping, err := q.SignaturesOfPersonForUpdate(ctx, someone(to))
	if err != nil {
		return err
	}
	signed := map[uuid.UUID]bool{}
	for _, g := range keeping {
		if g.Status == "confirmed" {
			signed[g.PetitionID] = true
		}
	}
	moving, err := q.SignaturesOfPersonForUpdate(ctx, someone(from))
	if err != nil {
		return err
	}
	for _, g := range moving {
		duplicate := g.Status == "confirmed" && signed[g.PetitionID]
		if err := q.MoveSignature(ctx, petitionsdb.MoveSignatureParams{ID: g.ID, PersonID: someone(to), Duplicate: duplicate}); err != nil {
			return err
		}
		if g.Status == "confirmed" {
			signed[g.PetitionID] = true
		}
	}
	return nil
}

// TimelineEntry is a petition a person signed, on their timeline
// (decision 0054).
type TimelineEntry struct {
	// ID is the signature's.
	ID         uuid.UUID
	PetitionID uuid.UUID
	// TitleEN and TitleFR are the petition's; at least one is set.
	TitleEN, TitleFR *string
	At               time.Time
}

// Timeline returns the petitions a person signed, newest first, before
// (beforeAt, beforeID) when beforeAt is set. Run inside a transaction for
// the tenant.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]TimelineEntry, error) {
	rows, err := petitionsdb.New(tx).Timeline(ctx, petitionsdb.TimelineParams{
		PersonID: someone(personID), BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	out := make([]TimelineEntry, len(rows))
	for i, r := range rows {
		out[i] = TimelineEntry{ID: r.ID, PetitionID: r.PetitionID, TitleEN: r.TitleEn, TitleFR: r.TitleFr, At: r.At}
	}
	return out, err
}

// TimelineAt returns when a signature on a person's timeline was
// confirmed; ok is false for one that is not there.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = petitionsdb.New(tx).TimelineAt(ctx, petitionsdb.TimelineAtParams{ID: id, PersonID: someone(personID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// The functions below are for package purge (decision 0021), inside
// database.WithPurge.

// PurgePetitionsOf deletes for good the people's signatures, before the
// people go. It returns how many went.
func PurgePetitionsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return petitionsdb.New(tx).PurgeSignaturesOfPeople(ctx, personIDs)
}

// PurgePetitionsRetention deletes for good the signatures never confirmed
// that ran out before now (what strangers typed), and petitions deleted
// before deleted, with their signatures. It returns how many petitions
// and signatures went.
func PurgePetitionsRetention(ctx context.Context, tx pgx.Tx, deleted, now time.Time) (int64, error) {
	q := petitionsdb.New(tx)
	pending, err := q.PurgeExpiredPending(ctx, &now)
	if err != nil {
		return 0, err
	}
	signatures, err := q.PurgeSignaturesOfDeletedPetitions(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	petitions, err := q.PurgeDeletedPetitions(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	return pending + signatures + petitions, nil
}
