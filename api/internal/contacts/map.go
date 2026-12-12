package contacts

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// The map (decision 0075): the geo module asks here for the people a list
// filter matches in a part of the map, as cells or as households. The
// points come from the geo module's household_points_in; this module adds
// who lives there.

// Box is a part of the map in degrees, west to east and south to north.
type Box struct {
	West, South, East, North float64
}

// MapCell counts the people matched in one square of the grid: X and Y
// are the square's number from 0°, west to east and south to north, and
// MeanLon and MeanLat the average point of those people. The caller
// decides whether a cell holds enough households to show it.
type MapCell struct {
	X, Y             int64
	Households       int
	People           int
	MeanLon, MeanLat float64
}

// MapHousehold is one household and the people matched in it, for the
// map up close.
type MapHousehold struct {
	ID       uuid.UUID
	Lon, Lat float64
	People   []PersonName
}

// MapFilter is whom the map shows: those Filter matches and, when
// PersonIDs is not nil, only those of them (the cases layer passes the
// people with a case; an empty list shows no one).
type MapFilter struct {
	Filter    ListFilter
	PersonIDs []uuid.UUID
}

// CheckMapFilter checks a list filter against the tenant's tags and fields
// as saving a list does. tx must come from database.WithTenant.
func CheckMapFilter(ctx context.Context, tx pgx.Tx, f ListFilter) error {
	_, err := validListFilter(ctx, contactsdb.New(tx), f)
	return err
}

// MapCells counts the people matched in the box, in squares of grid
// degrees, at most max squares; more says the box held more.
func MapCells(ctx context.Context, tx pgx.Tx, box Box, grid float64, f MapFilter, limit int) (cells []MapCell, more bool, err error) {
	if f.PersonIDs != nil && len(f.PersonIDs) == 0 {
		return nil, false, nil
	}
	p, err := filterParams(f.Filter)
	if err != nil {
		return nil, false, err
	}
	rows, err := contactsdb.New(tx).MapCells(ctx, contactsdb.MapCellsParams{
		Grid: grid, PersonIds: f.PersonIDs,
		FilterLanguage: p.FilterLanguage, Language: p.Language, TagIds: p.TagIds,
		ConsentChannel: p.ConsentChannel, ConsentStatus: p.ConsentStatus,
		City: p.City, PostalPrefix: p.PostalPrefix, DistrictID: p.DistrictID,
		FieldConditions: p.FieldConditions, HasEmail: p.HasEmail, HasPhone: p.HasPhone,
		MaxCells: int32(limit + 1), //nolint:gosec // a small constant
		West:     box.West, South: box.South, East: box.East, North: box.North,
	})
	if err != nil {
		return nil, false, fmt.Errorf("contacts: map cells: %w", err)
	}
	if len(rows) > limit {
		rows, more = rows[:limit], true
	}
	cells = make([]MapCell, len(rows))
	for i, r := range rows {
		cells[i] = MapCell{X: r.CellX, Y: r.CellY, Households: int(r.Households), People: int(r.People), MeanLon: r.MeanLon, MeanLat: r.MeanLat}
	}
	return cells, more, nil
}

// MapHouseholds returns the households in the box with the people matched
// in each, at most limit households; more says the box held more.
func MapHouseholds(ctx context.Context, tx pgx.Tx, box Box, f MapFilter, limit int) (households []MapHousehold, more bool, err error) {
	if f.PersonIDs != nil && len(f.PersonIDs) == 0 {
		return nil, false, nil
	}
	p, err := filterParams(f.Filter)
	if err != nil {
		return nil, false, err
	}
	rows, err := contactsdb.New(tx).MapHouseholds(ctx, contactsdb.MapHouseholdsParams{
		West: box.West, South: box.South, East: box.East, North: box.North,
		PersonIds:      f.PersonIDs,
		FilterLanguage: p.FilterLanguage, Language: p.Language, TagIds: p.TagIds,
		ConsentChannel: p.ConsentChannel, ConsentStatus: p.ConsentStatus,
		City: p.City, PostalPrefix: p.PostalPrefix, DistrictID: p.DistrictID,
		FieldConditions: p.FieldConditions, HasEmail: p.HasEmail, HasPhone: p.HasPhone,
		MaxHouseholds: int32(limit + 1), //nolint:gosec // a small constant
	})
	if err != nil {
		return nil, false, fmt.Errorf("contacts: map households: %w", err)
	}
	for _, r := range rows {
		if !r.HouseholdID.Valid {
			continue
		}
		if n := len(households); n == 0 || households[n-1].ID != r.HouseholdID.UUID {
			households = append(households, MapHousehold{ID: r.HouseholdID.UUID, Lon: r.Lon, Lat: r.Lat})
		}
		h := &households[len(households)-1]
		h.People = append(h.People, PersonName{ID: r.PersonID, FirstName: r.FirstName, LastName: r.LastName})
	}
	if len(households) > limit {
		households, more = households[:limit], true
	}
	return households, more, nil
}
