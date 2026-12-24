package contacts

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// MaxFound is the most people Find counts and names by id.
const MaxFound = 50_000

// Found is everyone a filter matches: the first of them in full, and the
// ids of all of them.
type Found struct {
	People []Person
	IDs    []uuid.UUID
	// More means MaxFound was reached: IDs holds only the first.
	More bool
}

// Find returns everyone who matches a list's filter and, when search is
// not empty, search text, without saving a list (decision 0102). show is
// how many come in full.
func (s *Service) Find(ctx context.Context, user auth.User, m tenants.Membership, f ListFilter, search string, show int) (Found, error) {
	return s.find(ctx, user, m, f, search, show, MaxFound)
}

func (s *Service) find(ctx context.Context, user auth.User, m tenants.Membership, f ListFilter, search string, show, most int) (Found, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return Found{}, err
	}
	var pattern, phone *string
	if search != "" {
		p, ph, err := searchPatterns(search)
		if err != nil {
			return Found{}, err
		}
		pattern = &p
		if ph != "" {
			phone = &ph
		}
	}
	var out Found
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		encoded, err := validListFilter(ctx, q, f)
		if err != nil {
			return err
		}
		var clean ListFilter
		if err := json.Unmarshal(encoded, &clean); err != nil {
			return err
		}
		params, err := filterParams(clean)
		if err != nil {
			return err
		}
		params.Pattern, params.PhonePattern = pattern, phone
		params.PageSize = int32(most) + 1 //nolint:gosec // most is at most MaxFound
		rows, err := q.ListPeople(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > most {
			rows, out.More = rows[:most], true
		}
		out.IDs = make([]uuid.UUID, len(rows))
		for i, r := range rows {
			out.IDs[i] = r.ID
		}
		out.People, err = load(ctx, q, rows[:min(show, len(rows))])
		return err
	})
	if err != nil {
		return Found{}, wrap("finding people", err)
	}
	return out, nil
}
