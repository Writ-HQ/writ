package contacts

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The unique constraint that makes an address one household.
const householdAddressConstraint = "households_address_key_key"

// GetHousehold returns a household with the people who live there.
func (s *Service) GetHousehold(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Household, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return Household{}, err
	}
	var out Household
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		row, err := q.GetHousehold(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = withMembers(ctx, q, row)
		return err
	})
	if err != nil {
		return Household{}, wrap("reading a household", err)
	}
	return out, nil
}

// UpdateHousehold changes the address of a household, for everyone who
// lives there. If the tenant already has a household at the new address,
// everyone moves into that one instead, and it is returned: the two were
// the same place written two ways.
func (s *Service) UpdateHousehold(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, a Address) (Household, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Household{}, err
	}
	a, err := validAddress("address", a)
	if err != nil {
		return Household{}, err
	}
	key := addressKey(a)

	var out Household
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		current, err := q.GetHouseholdForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}

		if key != current.AddressKey {
			other, err := q.FindHouseholdByKey(ctx, key)
			switch {
			case err == nil:
				if _, err := q.MoveHouseholdMembers(ctx, contactsdb.MoveHouseholdMembersParams{
					FromHousehold: current.ID, ToHousehold: other.ID,
				}); err != nil {
					return err
				}
				out, err = withMembers(ctx, q, other)
				return err
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}

		row, err := q.SetHouseholdAddress(ctx, contactsdb.SetHouseholdAddressParams{
			ID: id, Line1: a.Line1, Line2: optional(a.Line2), City: a.City, Region: optional(a.Region),
			PostalCode: optional(a.PostalCode), Country: a.Country, AddressKey: key,
		})
		if uniqueViolationOf(err, householdAddressConstraint) {
			// Another request made a household at this address after
			// the lookup above.
			return ErrConflict
		}
		if err != nil {
			return err
		}
		out, err = withMembers(ctx, q, row)
		return err
	})
	if err != nil {
		return Household{}, wrap("changing a household's address", err)
	}
	return out, nil
}

// findOrCreateHousehold returns the tenant's household at an address,
// creating it if there is none. a must have passed validAddress.
func findOrCreateHousehold(ctx context.Context, q *contactsdb.Queries, a Address) (contactsdb.Household, error) {
	key := addressKey(a)
	row, err := q.CreateHousehold(ctx, contactsdb.CreateHouseholdParams{
		Line1: a.Line1, Line2: optional(a.Line2), City: a.City, Region: optional(a.Region),
		PostalCode: optional(a.PostalCode), Country: a.Country, AddressKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// The tenant has a household there already.
		return q.FindHouseholdByKey(ctx, key)
	}
	return row, err
}

func withMembers(ctx context.Context, q *contactsdb.Queries, row contactsdb.Household) (Household, error) {
	members, err := q.ListHouseholdMembers(ctx, uuid.NullUUID{UUID: row.ID, Valid: true})
	if err != nil {
		return Household{}, err
	}
	h := toHousehold(row)
	h.Members = make([]HouseholdMember, len(members))
	for i, member := range members {
		h.Members[i] = HouseholdMember{ID: member.ID, FirstName: member.FirstName, LastName: member.LastName}
	}
	return h, nil
}

func toHousehold(row contactsdb.Household) Household {
	return Household{
		ID: row.ID,
		Address: Address{
			Line1: row.Line1, Line2: deref(row.Line2), City: row.City, Region: deref(row.Region),
			PostalCode: deref(row.PostalCode), Country: row.Country,
		},
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
