package geo

import (
	"testing"

	"github.com/Writ-HQ/writ/api/internal/contacts"
)

// A cell sits at its people's average point only once it holds
// MeanHouseholds households; fewer stay at the centre, so no one
// household's point can be worked out (decision 0075).
func TestCellOf(t *testing.T) {
	const grid = 0.5
	c := contacts.MapCell{X: -152, Y: 90, People: 9, MeanLon: -75.81, MeanLat: 45.33}
	for _, tc := range []struct {
		households int
		lon, lat   float64
	}{
		{1, -75.75, 45.25},
		{MeanHouseholds - 1, -75.75, 45.25},
		{MeanHouseholds, -75.81, 45.33},
		{40, -75.81, 45.33},
	} {
		c.Households = tc.households
		got := cellOf(c, grid)
		if got.Lon != tc.lon || got.Lat != tc.lat || got.Households != tc.households || got.People != 9 {
			t.Errorf("%d households: cell at %v, %v (%+v); want %v, %v", tc.households, got.Lon, got.Lat, got, tc.lon, tc.lat)
		}
	}
}
