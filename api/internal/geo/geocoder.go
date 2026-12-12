// Package geo places households on a map and in ridings (decision 0075).
//
// Writ geocodes addresses itself, in PostgreSQL with PostGIS, against
// open data loaded by cmd/geodata: Statistics Canada's Open Database of
// Addresses, OpenStreetMap address points, its postal area boundaries and
// Elections Canada's electoral districts. No address leaves Writ. The
// Geocoder interface is the seam where another geocoder (Pelias) can
// take over later.
package geo

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
)

// Accuracy says how a household was placed.
type Accuracy string

// The accuracies, best first.
const (
	// AccuracyAddress: the same civic number on the same street.
	AccuracyAddress Accuracy = "address"
	// AccuracyStreet: the nearest civic number on the same street.
	AccuracyStreet Accuracy = "street"
	// AccuracyPostalArea: somewhere in the postal code's area (its first
	// three characters).
	AccuracyPostalArea Accuracy = "postal_area"
	// AccuracyNone: nothing placed it.
	AccuracyNone Accuracy = "none"
)

// Placement is where an address is.
type Placement struct {
	Lon, Lat float64
	Accuracy Accuracy
	// DataSetID is the file of reference data that placed it.
	DataSetID uuid.NullUUID
}

// Geocoder finds where an address is. Place returns AccuracyNone, with
// no error, for an address it cannot place.
type Geocoder interface {
	Place(ctx context.Context, tx pgx.Tx, a contacts.Address) (Placement, error)
}

// PostGIS is Writ's own geocoder: the geo_place function of migration
// 00086 over the reference tables.
type PostGIS struct{}

// Place looks the address up, best match first.
func (PostGIS) Place(ctx context.Context, tx pgx.Tx, a contacts.Address) (Placement, error) {
	k, ok := KeyOf(a)
	if !ok {
		return Placement{Accuracy: AccuracyNone}, nil
	}
	row, err := geodb.New(tx).Place(ctx, geodb.PlaceParams{
		Province: &k.Province, Municipality: &k.Municipality, Street: nullIfEmpty(k.Street), Number: nullIfEmpty(k.Number),
		NumberInt: int32(min(k.NumberInt, 1<<30)), Fsa: nullIfEmpty(k.FSA), //nolint:gosec // bounded above
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Placement{Accuracy: AccuracyNone}, nil
	}
	if err != nil {
		return Placement{}, err
	}
	return Placement{Lon: row.Lon, Lat: row.Lat, Accuracy: Accuracy(row.Accuracy), DataSetID: uuid.NullUUID{UUID: row.DataSetID, Valid: true}}, nil
}

// KeyOf makes the matching key of a household's address. ok is false
// for an address Writ cannot place: outside Canada, or with no province.
func KeyOf(a contacts.Address) (Key, bool) {
	if a.Country != "CA" || !ValidProvince(strings.ToUpper(a.Region)) {
		return Key{}, false
	}
	k := Key{Province: strings.ToUpper(a.Region), Municipality: MunicipalityKey(a.City), FSA: FSA(a.PostalCode)}
	if number, n, street, ok := ParseLine1(a.Line1); ok {
		k.Number, k.NumberInt, k.Street = number, n, street
	}
	if k.Municipality == "" && k.FSA == "" {
		return Key{}, false
	}
	return k, true
}

// AddressHash is what a placement is remembered by: a changed address
// is placed again, an unchanged one is not.
func AddressHash(a contacts.Address) []byte {
	h := sha256.New()
	for _, part := range []string{a.Line1, a.Line2, a.City, a.Region, a.PostalCode, a.Country} {
		h.Write([]byte(strings.ToLower(strings.TrimSpace(part))))
		h.Write([]byte{0})
	}
	return h.Sum(nil)
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
