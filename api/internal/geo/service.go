package geo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var (
	// ErrNotFound means the household, set or riding does not exist (in
	// the tenant, for a household).
	ErrNotFound = errors.New("geo: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("geo: not allowed")
)

// InvalidError is input that cannot be accepted, naming the field.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "geo: " + e.Message }

// maxQueryRunes is how long a search for a riding's name may be.
const maxQueryRunes = 100

// Set is a set of electoral boundaries.
type Set struct {
	ID          uuid.UUID
	Level       string
	Province    string
	NameEN      string
	NameFR      string
	EffectiveOn time.Time
	Source      string
	Licence     string
	Districts   int
}

// District is one riding.
type District struct {
	ID     uuid.UUID
	SetID  uuid.UUID
	Code   string
	NameEN string
	NameFR string
	// Set is filled where a riding is shown on its own (a household's,
	// the workspace's), without its count.
	Set Set
}

// HouseholdPlace is how a household was placed and its ridings. Accuracy
// is "pending" until the job has looked at it.
type HouseholdPlace struct {
	Accuracy  string
	PlacedAt  *time.Time
	Districts []District
}

// Service answers questions about places and keeps the workspace's
// riding.
type Service struct {
	db database.Beginner
}

// NewService returns a Service.
func NewService(db database.Beginner) *Service { return &Service{db: db} }

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// HouseholdPlace returns where a household of the tenant was placed.
func (s *Service) HouseholdPlace(ctx context.Context, user auth.User, m tenants.Membership, householdID uuid.UUID) (HouseholdPlace, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return HouseholdPlace{}, err
	}
	out := HouseholdPlace{Accuracy: "pending", Districts: []District{}}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if _, err := contacts.HouseholdAddressOf(ctx, tx, householdID); err != nil {
			if errors.Is(err, contacts.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		q := geodb.New(tx)
		point, err := q.GetHouseholdPoint(ctx, householdID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		out.Accuracy, out.PlacedAt = point.Accuracy, &point.PlacedAt
		rows, err := q.HouseholdDistricts(ctx, householdID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Districts = append(out.Districts, District{ID: r.ID, SetID: r.SetID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, Set: Set{
				ID: r.SetID, Level: r.Level, Province: deref(r.Province), NameEN: r.SetNameEn, NameFR: r.SetNameFr, EffectiveOn: r.EffectiveOn,
			}})
		}
		return nil
	})
	return out, wrap("reading a household's place", err)
}

// Sets lists the sets of boundaries Writ knows.
func (s *Service) Sets(ctx context.Context, user auth.User, m tenants.Membership) ([]Set, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, err
	}
	var out []Set
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := geodb.New(tx).ListDistrictSets(ctx)
		if err != nil {
			return err
		}
		out = make([]Set, len(rows))
		for i, r := range rows {
			out[i] = Set{ID: r.ID, Level: r.Level, Province: deref(r.Province), NameEN: r.NameEn, NameFR: r.NameFr, EffectiveOn: r.EffectiveOn,
				Source: r.Source, Licence: r.Licence, Districts: int(r.Districts)}
		}
		return nil
	})
	return out, wrap("listing district sets", err)
}

// Districts lists one set's ridings, those whose name contains query when
// it is not empty.
func (s *Service) Districts(ctx context.Context, user auth.User, m tenants.Membership, setID uuid.UUID, query string) ([]District, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxQueryRunes {
		return nil, &InvalidError{Field: "q", Message: fmt.Sprintf("q must be at most %d characters.", maxQueryRunes)}
	}
	var pattern *string
	if query != "" {
		p := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(query)) + "%"
		pattern = &p
	}
	var out []District
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		sets, err := q.ListDistrictSets(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, set := range sets {
			found = found || set.ID == setID
		}
		if !found {
			return ErrNotFound
		}
		rows, err := q.ListDistricts(ctx, geodb.ListDistrictsParams{SetID: setID, Pattern: pattern})
		if err != nil {
			return err
		}
		out = make([]District, len(rows))
		for i, r := range rows {
			out[i] = District{ID: r.ID, SetID: r.SetID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr}
		}
		return nil
	})
	return out, wrap("listing districts", err)
}

// Riding returns the workspace's riding, nil when none is chosen.
func (s *Service) Riding(ctx context.Context, user auth.User, m tenants.Membership) (*District, error) {
	if err := allowed(m, tenants.TenantRead); err != nil {
		return nil, err
	}
	var out *District
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = riding(ctx, geodb.New(tx))
		return err
	})
	return out, wrap("reading the riding", err)
}

// SetRiding chooses the workspace's riding.
func (s *Service) SetRiding(ctx context.Context, user auth.User, m tenants.Membership, districtID uuid.UUID) (*District, error) {
	if err := allowed(m, tenants.TenantUpdate); err != nil {
		return nil, err
	}
	var out *District
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		if _, err := q.GetDistrict(ctx, districtID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return &InvalidError{Field: "district_id", Message: "district_id is not a riding Writ knows."}
			}
			return err
		}
		if err := q.SetRiding(ctx, geodb.SetRidingParams{DistrictID: uuid.NullUUID{UUID: districtID, Valid: true}, ChosenBy: uuid.NullUUID{UUID: user.ID, Valid: true}}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "riding.chosen", EntityType: "tenant", EntityID: m.Tenant.ID,
			Metadata: map[string]any{"district_id": districtID.String()},
		}); err != nil {
			return err
		}
		var err error
		out, err = riding(ctx, q)
		return err
	})
	return out, wrap("choosing the riding", err)
}

// ClearRiding removes the workspace's riding, if it had one.
func (s *Service) ClearRiding(ctx context.Context, user auth.User, m tenants.Membership) error {
	if err := allowed(m, tenants.TenantUpdate); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := geodb.New(tx).ClearRiding(ctx, uuid.NullUUID{UUID: user.ID, Valid: true})
		if err != nil || n == 0 {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "riding.cleared", EntityType: "tenant", EntityID: m.Tenant.ID,
		})
	})
	return wrap("clearing the riding", err)
}

func riding(ctx context.Context, q *geodb.Queries) (*District, error) {
	r, err := q.GetRiding(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d, err := q.GetDistrict(ctx, r.DistrictID)
	if err != nil {
		return nil, err
	}
	return &District{ID: d.ID, SetID: d.SetID, Code: d.Code, NameEN: d.NameEn, NameFR: d.NameFr, Set: Set{
		ID: d.SetID, Level: d.Level, Province: deref(d.Province), NameEN: d.SetNameEn, NameFR: d.SetNameFr, EffectiveOn: d.EffectiveOn,
	}}, nil
}

// HasBoundaries says whether the export has a Riding column: the
// workspace chose a riding, or Writ has a federal set of boundaries.
func HasBoundaries(ctx context.Context, tx pgx.Tx) (bool, error) {
	q := geodb.New(tx)
	if r, err := riding(ctx, q); err != nil || r != nil {
		return r != nil, err
	}
	_, err := q.LatestFederalSet(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// RidingNames returns, for each household given that is in one, the name
// of its riding in English and French, inside tx: the riding of the set
// of the workspace's own riding, or of the latest federal set when it has
// none. For the export's Riding column.
func RidingNames(ctx context.Context, tx pgx.Tx, households []uuid.UUID) (map[uuid.UUID][2]string, error) {
	q := geodb.New(tx)
	var setID uuid.UUID
	r, err := riding(ctx, q)
	switch {
	case err != nil:
		return nil, err
	case r != nil:
		setID = r.SetID
	default:
		id, err := q.LatestFederalSet(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return map[uuid.UUID][2]string{}, nil
		}
		if err != nil {
			return nil, err
		}
		setID = id
	}
	rows, err := q.DistrictsOfHouseholds(ctx, geodb.DistrictsOfHouseholdsParams{SetID: setID, Ids: households})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][2]string, len(rows))
	for _, row := range rows {
		out[row.HouseholdID] = [2]string{row.NameEn, row.NameFr}
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	var inv *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.As(err, &inv) {
		return err
	}
	return fmt.Errorf("geo: %s: %w", doing, err)
}
