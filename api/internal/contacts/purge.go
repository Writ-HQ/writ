package contacts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// The purge tool's functions. They delete for good and run only inside
// database.WithPurge. Other modules' rows about the people (cases) must
// be purged first, in the same transaction.

// ErasureSet returns the person and everyone merged into them, at any
// depth, or nothing if there is no such person.
func ErasureSet(ctx context.Context, tx pgx.Tx, personID uuid.UUID) ([]uuid.UUID, error) {
	return contactsdb.New(tx).ErasureSet(ctx, personID)
}

// PeopleDeletedBefore returns the people deleted before a time, merged
// duplicates included.
func PeopleDeletedBefore(ctx context.Context, tx pgx.Tx, before time.Time) ([]uuid.UUID, error) {
	return contactsdb.New(tx).PeopleDeletedBefore(ctx, &before)
}

// PurgePeople deletes the people with their emails, phones, tags, field
// values and consent history, and any household left with no one in it.
// It says how many people.
func PurgePeople(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	q := contactsdb.New(tx)
	for _, purge := range []func(context.Context, []uuid.UUID) (int64, error){
		q.PurgeConsentOfPeople, q.PurgeFieldValuesOfPeople, q.PurgeTagsOfPeople,
		q.PurgeOrganisationLinksOfPeople, q.PurgeRelationshipsOfPeople,
		q.PurgeEmailsOfPeople, q.PurgePhonesOfPeople,
	} {
		if _, err := purge(ctx, ids); err != nil {
			return 0, err
		}
	}
	households, err := q.PurgePeople(ctx, ids)
	if err != nil {
		return 0, err
	}
	var homes []uuid.UUID
	for _, h := range households {
		if h.Valid {
			homes = append(homes, h.UUID)
		}
	}
	if len(homes) > 0 {
		if _, err := q.PurgeEmptyHouseholds(ctx, homes); err != nil {
			return 0, err
		}
	}
	return int64(len(households)), nil
}

// PurgeDeletedOrganisations removes for good the organisations deleted
// before the time, and every link to them, and returns how many
// organisations that was. Only the purge tool calls it, inside
// database.WithPurge.
func PurgeDeletedOrganisations(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	q := contactsdb.New(tx)
	if _, err := q.PurgeLinksToOrganisationsDeletedBefore(ctx, &before); err != nil {
		return 0, err
	}
	return q.PurgeOrganisationsDeletedBefore(ctx, &before)
}
