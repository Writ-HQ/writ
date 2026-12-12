package geo

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The map page (decision 0075, part 2).
const (
	// DetailZoom is the zoom from which the map shows each household and
	// its people rather than counts.
	DetailZoom = 16
	// MaxZoom is the deepest zoom a map asks for.
	MaxZoom = 22
	// MaxShapeZoom is the deepest zoom an outline is simplified for; a
	// closer map draws that one.
	MaxShapeZoom = 14
	// maxCells and maxHouseholds bound one answer: more than a screen
	// shows.
	maxCells      = 4000
	maxHouseholds = 500
	// maxCasePeople bounds the people the cases layer looks for.
	maxCasePeople = 50000
	// cellPixels is a cell's size on the screen: maps draw the world 512
	// pixels wide at zoom 0.
	cellPixels = 64
	// MeanHouseholds is how many households a cell needs before its
	// people's average point is shown instead of its centre: an average
	// of fewer could come close to giving one household's point away.
	MeanHouseholds = 5
)

// Map layers.
const (
	LayerPeople = "people"
	LayerCases  = "cases"
)

// MapQuery is a part of the map and whom to show in it.
type MapQuery struct {
	Box   contacts.Box
	Zoom  int
	Layer string
	// People filters the people layer as a list does.
	People contacts.ListFilter
	// Cases filters the cases layer.
	Cases cases.MapFilter
}

// MapCell counts the people in one square. Lon and Lat are the average
// point of its people when it holds MeanHouseholds households or more, so
// that the count sits where they are and stays there as the map zooms;
// otherwise its centre. Never a household's point.
type MapCell struct {
	Lon, Lat   float64
	Households int
	People     int
}

// MapResult is cells below DetailZoom, households from it.
type MapResult struct {
	// Grid is the cells' size in degrees, 0 with households.
	Grid       float64
	Cells      []MapCell
	Households []contacts.MapHousehold
	// Truncated says more was there than the answer holds.
	Truncated bool
}

// Shape is a riding's outline: GeoJSON MultiPolygon coordinates.
type Shape struct {
	ID          uuid.UUID
	Coordinates [][][][]float64
}

// GridFor is the size of a cell, in degrees, at a zoom.
func GridFor(zoom int) float64 {
	return 360.0 * cellPixels / (512 * math.Exp2(float64(zoom)))
}

func validBox(b contacts.Box) error {
	for _, v := range []float64{b.West, b.South, b.East, b.North} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return &InvalidError{Field: "west", Message: "The box's edges must be numbers."}
		}
	}
	switch {
	case b.West < -180 || b.East > 180 || b.West >= b.East:
		return &InvalidError{Field: "west", Message: "west must be less than east, both from -180 to 180."}
	case b.South < -90 || b.North > 90 || b.South >= b.North:
		return &InvalidError{Field: "south", Message: "south must be less than north, both from -90 to 90."}
	}
	return nil
}

// Map returns the people, or the people with open cases, in a part of
// the map.
func (s *Service) Map(ctx context.Context, user auth.User, m tenants.Membership, q MapQuery) (MapResult, error) {
	if err := allowed(m, tenants.MapRead); err != nil {
		return MapResult{}, err
	}
	switch q.Layer {
	case LayerPeople:
	case LayerCases:
		if err := allowed(m, tenants.CaseRead); err != nil {
			return MapResult{}, err
		}
	default:
		return MapResult{}, &InvalidError{Field: "layer", Message: "layer must be people or cases."}
	}
	if err := validBox(q.Box); err != nil {
		return MapResult{}, err
	}
	if q.Zoom < 0 || q.Zoom > MaxZoom {
		return MapResult{}, &InvalidError{Field: "zoom", Message: "zoom must be from 0 to 22."}
	}
	out := MapResult{Cells: []MapCell{}, Households: []contacts.MapHousehold{}}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var f contacts.MapFilter
		if q.Layer == LayerPeople {
			if err := contacts.CheckMapFilter(ctx, tx, q.People); err != nil {
				return err
			}
			f.Filter = q.People
		} else {
			people, more, err := cases.PeopleWithCases(ctx, tx, q.Cases, maxCasePeople)
			if err != nil {
				return err
			}
			f.PersonIDs, out.Truncated = people, more
		}
		if q.Zoom >= DetailZoom {
			households, more, err := contacts.MapHouseholds(ctx, tx, q.Box, f, maxHouseholds)
			if err != nil {
				return err
			}
			if households != nil {
				out.Households = households
			}
			out.Truncated = out.Truncated || more
			return nil
		}
		out.Grid = GridFor(q.Zoom)
		cells, more, err := contacts.MapCells(ctx, tx, q.Box, out.Grid, f, maxCells)
		if err != nil {
			return err
		}
		for _, c := range cells {
			out.Cells = append(out.Cells, cellOf(c, out.Grid))
		}
		out.Truncated = out.Truncated || more
		return nil
	})
	return out, wrap("reading the map", err)
}

// DistrictShape returns a riding's outline simplified for a zoom (about a
// pixel), up to MaxShapeZoom.
func (s *Service) DistrictShape(ctx context.Context, user auth.User, m tenants.Membership, districtID uuid.UUID, zoom int) (Shape, error) {
	if err := allowed(m, tenants.MapRead); err != nil {
		return Shape{}, err
	}
	if zoom < 0 || zoom > MaxShapeZoom {
		return Shape{}, &InvalidError{Field: "zoom", Message: "zoom must be from 0 to 14."}
	}
	out := Shape{ID: districtID}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		raw, err := geodb.New(tx).DistrictShape(ctx, geodb.DistrictShapeParams{DistrictID: districtID, Tolerance: GridFor(zoom) / cellPixels})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var geo struct {
			Type        string          `json:"type"`
			Coordinates [][][][]float64 `json:"coordinates"`
		}
		if err := json.Unmarshal([]byte(raw), &geo); err != nil {
			return err
		}
		out.Coordinates = geo.Coordinates
		if out.Coordinates == nil {
			out.Coordinates = [][][][]float64{}
		}
		return nil
	})
	return out, wrap("reading a riding's outline", err)
}

// DistrictAt returns the riding of a set at a point on the map.
func (s *Service) DistrictAt(ctx context.Context, user auth.User, m tenants.Membership, setID uuid.UUID, lon, lat float64) (District, error) {
	if err := allowed(m, tenants.MapRead); err != nil {
		return District{}, err
	}
	if math.IsNaN(lon) || math.IsNaN(lat) || lon < -180 || lon > 180 || lat < -90 || lat > 90 {
		return District{}, &InvalidError{Field: "lon", Message: "lon must be from -180 to 180 and lat from -90 to 90."}
	}
	var out District
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		id, err := q.DistrictAt(ctx, geodb.DistrictAtParams{SetID: setID, Lon: lon, Lat: lat})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		d, err := q.GetDistrict(ctx, id)
		if err != nil {
			return err
		}
		out = District{ID: d.ID, SetID: d.SetID, Code: d.Code, NameEN: d.NameEn, NameFR: d.NameFr}
		return nil
	})
	return out, wrap("finding the riding at a point", err)
}

// cellOf places a cell: at its people's average point when it holds
// MeanHouseholds households or more, otherwise at its centre.
func cellOf(c contacts.MapCell, grid float64) MapCell {
	cell := MapCell{Lon: (float64(c.X) + 0.5) * grid, Lat: (float64(c.Y) + 0.5) * grid, Households: c.Households, People: c.People}
	if c.Households >= MeanHouseholds {
		cell.Lon, cell.Lat = c.MeanLon, c.MeanLat
	}
	return cell
}
