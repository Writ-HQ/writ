package contacts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// AddressedHousehold is a household's address as the geo module places
// it (decision 0075).
type AddressedHousehold struct {
	ID        uuid.UUID
	Address   Address
	UpdatedAt time.Time
}

// HouseholdsChangedSince returns up to limit of the tenant's households
// changed at or after since, in (UpdatedAt, ID) order after the one given
// by afterUpdated and afterID (zero values for the first page), inside tx.
func HouseholdsChangedSince(ctx context.Context, tx pgx.Tx, since, afterUpdated time.Time, afterID uuid.UUID, limit int) ([]AddressedHousehold, error) {
	if limit < 1 || limit > 5000 {
		return nil, errors.New("contacts: households page out of range")
	}
	if afterUpdated.IsZero() {
		afterUpdated = since.Add(-time.Microsecond)
	}
	rows, err := contactsdb.New(tx).HouseholdsChangedSince(ctx, contactsdb.HouseholdsChangedSinceParams{
		Since: since, AfterUpdated: afterUpdated, AfterID: afterID, PageSize: int32(limit), //nolint:gosec // checked above
	})
	if err != nil {
		return nil, err
	}
	out := make([]AddressedHousehold, len(rows))
	for i, r := range rows {
		out[i] = AddressedHousehold{ID: r.ID, UpdatedAt: r.UpdatedAt, Address: Address{
			Line1: r.Line1, Line2: deref(r.Line2), City: r.City, Region: deref(r.Region), PostalCode: deref(r.PostalCode), Country: r.Country,
		}}
	}
	return out, nil
}

// HouseholdAddressOf returns one of the tenant's households with its
// address, inside tx: ErrNotFound when there is none.
func HouseholdAddressOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AddressedHousehold, error) {
	r, err := contactsdb.New(tx).HouseholdAddress(ctx, id)
	if err != nil {
		return AddressedHousehold{}, notFoundIfNoRows(err)
	}
	return AddressedHousehold{ID: r.ID, UpdatedAt: r.UpdatedAt, Address: Address{
		Line1: r.Line1, Line2: deref(r.Line2), City: r.City, Region: deref(r.Region), PostalCode: deref(r.PostalCode), Country: r.Country,
	}}, nil
}
