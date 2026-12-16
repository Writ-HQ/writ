package geo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
)

// The loader reads open data into the reference tables, for cmd/geodata.
// It runs as writ_owner, the only role the tables accept changes from.
// Nothing it reads is personal data: published addresses, postal areas
// and electoral boundaries.

// Source says where a file came from and under which licence.
type Source struct {
	Name        string
	URL         string
	Licence     string
	PublishedOn *time.Time
}

func (s Source) check() error {
	if strings.TrimSpace(s.Name) == "" || strings.TrimSpace(s.URL) == "" || strings.TrimSpace(s.Licence) == "" {
		return errors.New("geo: a source needs a name, a URL and a licence")
	}
	return nil
}

// LoadResult counts what a load did.
type LoadResult struct {
	DataSetID uuid.UUID
	Loaded    int
	Skipped   int
}

// addressBatch is how many rows go to the database at once.
const addressBatch = 20000

// provinceCodes are Statistics Canada's numeric province codes (pruid in
// the Open Database of Addresses).
var provinceCodes = map[string]string{
	"10": "NL", "11": "PE", "12": "NS", "13": "NB", "24": "QC", "35": "ON", "46": "MB",
	"47": "SK", "48": "AB", "59": "BC", "60": "YT", "61": "NT", "62": "NU",
}

// columns names each part the loader needs and the header names that
// carry it, in order of preference: the Open Database of Addresses' own,
// and a plain form for other sources (OpenStreetMap address points
// exported to CSV). A row takes a part from the first of its columns that
// is not blank: the Open Database's city is empty for whole providers
// (Ottawa, London, Kitchener), whose rows name the place only in csdname.
var columns = map[string][]string{
	"lat":      {"latitude", "lat", "y"},
	"lon":      {"longitude", "lon", "lng", "x"},
	"number":   {"street_no", "number", "addr:housenumber", "housenumber"},
	"street":   {"street", "addr:street"},
	"str_name": {"str_name"},
	"str_type": {"str_type"},
	"str_dir":  {"str_dir"},
	"city":     {"city", "addr:city", "csdname"},
	"province": {"province", "addr:province", "pruid"},
	"postal":   {"postal_code", "postcode", "addr:postcode"},
}

// LoadAddresses reads a CSV file of address points (the Open Database of
// Addresses, or any file with the same or the plain column names) as one
// data set. province is used for rows without one; "" requires every row
// to have its own. Rows that cannot be read (no number, street, place or
// coordinates in Canada) are skipped and counted.
func LoadAddresses(ctx context.Context, pool *pgxpool.Pool, r io.Reader, src Source, province string) (LoadResult, error) {
	if err := src.check(); err != nil {
		return LoadResult{}, err
	}
	if province != "" && !ValidProvince(province) {
		return LoadResult{}, fmt.Errorf("geo: %q is not a province code", province)
	}
	cr := csv.NewReader(bufio.NewReaderSize(r, 1<<20))
	cr.ReuseRecord = true
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return LoadResult{}, fmt.Errorf("geo: reading the header: %w", err)
	}
	index := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		if _, seen := index[h]; !seen {
			index[h] = i
		}
	}
	at := map[string][]int{}
	for part, names := range columns {
		for _, name := range names {
			if i, ok := index[name]; ok {
				at[part] = append(at[part], i)
			}
		}
	}
	for _, need := range []string{"lat", "lon", "number", "city"} {
		if _, ok := at[need]; !ok {
			return LoadResult{}, fmt.Errorf("geo: the file has no %s column", need)
		}
	}
	_, hasStreet := at["street"]
	_, hasName := at["str_name"]
	if !hasStreet && !hasName {
		return LoadResult{}, errors.New("geo: the file has no street column")
	}

	result := LoadResult{}
	result.DataSetID, err = newDataSet(ctx, pool, "addresses", src)
	if err != nil {
		return result, err
	}
	err = loadAddressRows(ctx, pool, cr, at, province, &result)
	return result, dropIfFailed(ctx, pool, result.DataSetID, err)
}

// loadAddressRows adds the file's rows to the data set in batches, each
// committed as it goes.
func loadAddressRows(ctx context.Context, pool *pgxpool.Pool, cr *csv.Reader, at map[string][]int, province string, result *LoadResult) error {
	field := func(rec []string, part string) string {
		for _, i := range at[part] {
			if i < len(rec) {
				if v := strings.TrimSpace(rec[i]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	batch := geodb.AddAddressesParams{DataSetID: result.DataSetID}
	size := 0
	flush := func() error {
		if size == 0 {
			return nil
		}
		n, err := geodb.New(pool).AddAddresses(ctx, batch)
		if err != nil {
			return fmt.Errorf("geo: adding addresses: %w", err)
		}
		result.Loaded += int(n)
		batch = geodb.AddAddressesParams{DataSetID: result.DataSetID}
		size = 0
		return nil
	}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("geo: reading row %d: %w", result.Loaded+result.Skipped+size+2, err)
		}
		if !addressRow(&batch, rec, field, province) {
			result.Skipped++
			continue
		}
		size++
		if size == addressBatch {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

// dropIfFailed deletes a data set whose load failed, with the rows already
// committed (they cascade), so that a partial set is never used; the load
// can then be run again whole.
func dropIfFailed(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID, err error) error {
	if err == nil {
		return nil
	}
	// The load may have failed because ctx ended: delete regardless.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if _, derr := geodb.New(pool).DeleteDataSet(cleanup, id); derr != nil {
		return fmt.Errorf("%w (and deleting the partial data set %s failed: %w)", err, id, derr)
	}
	return err
}

// DataSet is one loaded set of addresses or postal areas.
type DataSet struct {
	ID         uuid.UUID
	Kind, Name string
	Rows       int
	CreatedAt  time.Time
}

// DataSets lists every loaded set of addresses and postal areas, oldest
// first.
func DataSets(ctx context.Context, pool *pgxpool.Pool) ([]DataSet, error) {
	rows, err := geodb.New(pool).ListDataSets(ctx)
	if err != nil {
		return nil, fmt.Errorf("geo: listing data sets: %w", err)
	}
	sets := make([]DataSet, len(rows))
	for i, r := range rows {
		sets[i] = DataSet{ID: r.ID, Kind: r.Kind, Name: r.Name, Rows: int(r.RowsLoaded), CreatedAt: r.CreatedAt}
	}
	return sets, nil
}

// RemoveDataSet deletes a set of addresses or postal areas and its rows.
// Households placed from it keep their points until they are placed again
// (the job does so after any change). ErrNoDataSet when there is none.
func RemoveDataSet(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) error {
	n, err := geodb.New(pool).DeleteDataSet(ctx, id)
	if err != nil {
		return fmt.Errorf("geo: removing data set: %w", err)
	}
	if n == 0 {
		return ErrNoDataSet
	}
	return nil
}

// ErrNoDataSet means no data set has that id.
var ErrNoDataSet = errors.New("geo: no such data set")

// addressRow adds one record to the batch, or says it cannot be used.
func addressRow(b *geodb.AddAddressesParams, rec []string, field func([]string, string) string, defaultProvince string) bool {
	lat, err1 := strconv.ParseFloat(field(rec, "lat"), 64)
	lon, err2 := strconv.ParseFloat(field(rec, "lon"), 64)
	// Canada lies within these, roughly; anything outside is a mistake.
	if err1 != nil || err2 != nil || lat < 41 || lat > 84 || lon < -142 || lon > -52 {
		return false
	}
	province := strings.ToUpper(field(rec, "province"))
	if code, ok := provinceCodes[province]; ok {
		province = code
	}
	if province == "" {
		province = defaultProvince
	}
	if !ValidProvince(province) {
		return false
	}
	streetText := field(rec, "street")
	if streetText == "" {
		streetText = strings.Join(strings.Fields(field(rec, "str_name")+" "+field(rec, "str_type")+" "+field(rec, "str_dir")), " ")
	}
	number, n, street, ok := ParseLine1(field(rec, "number") + " " + streetText)
	if !ok {
		return false
	}
	municipality := MunicipalityKey(field(rec, "city"))
	if municipality == "" || len(municipality) > 200 || len(street) > 300 || len(number) > 20 {
		return false
	}
	// A row with a postal code that is not one keeps its point, without it.
	postal := PostalCode(field(rec, "postal"))
	b.Province, b.Municipality, b.Street = append(b.Province, province), append(b.Municipality, municipality), append(b.Street, street)
	b.Number, b.NumberInt, b.PostalCode = append(b.Number, number), append(b.NumberInt, int32(min(n, 1<<30))), append(b.PostalCode, postal) //nolint:gosec // bounded
	b.Lon, b.Lat = append(b.Lon, lon), append(b.Lat, lat)
	return true
}

func newDataSet(ctx context.Context, pool *pgxpool.Pool, kind string, src Source) (uuid.UUID, error) {
	id, err := geodb.New(pool).NewDataSet(ctx, geodb.NewDataSetParams{Kind: kind, Name: src.Name, Source: src.URL, Licence: src.Licence, PublishedOn: src.PublishedOn})
	if err != nil {
		return uuid.Nil, fmt.Errorf("geo: recording the data set: %w", err)
	}
	return id, nil
}

// feature is one GeoJSON feature: its properties and its geometry, kept
// as JSON for PostGIS to read.
type feature struct {
	Properties map[string]any  `json:"properties"`
	Geometry   json.RawMessage `json:"geometry"`
}

// eachFeature reads GeoJSON features from r: either one feature per line
// (GeoJSONSeq, as ogr2ogr writes it with -f GeoJSONSeq) or a whole
// FeatureCollection. Coordinates must be longitude and latitude
// (EPSG:4326: ogr2ogr -t_srs EPSG:4326).
func eachFeature(r io.Reader, fn func(feature) error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	start, err := br.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if bytes.Contains(start, []byte(`"FeatureCollection"`)) {
		var fc struct {
			Features []feature `json:"features"`
		}
		if err := json.NewDecoder(br).Decode(&fc); err != nil {
			return fmt.Errorf("geo: reading the feature collection: %w", err)
		}
		for _, f := range fc.Features {
			if err := fn(f); err != nil {
				return err
			}
		}
		return nil
	}
	line := 0
	for {
		text, err := br.ReadBytes('\n')
		text = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(text), []byte{0x1e}))
		if len(text) > 0 {
			line++
			var f feature
			if jerr := json.Unmarshal(text, &f); jerr != nil {
				return fmt.Errorf("geo: reading feature %d: %w", line, jerr)
			}
			if ferr := fn(f); ferr != nil {
				return ferr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func property(f feature, name string) string {
	v, ok := f.Properties[name]
	if !ok || v == nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// LoadPostalAreas reads the boundaries of forward sortation areas (the
// first three characters of postal codes), one feature each, with the
// code in the property codeProperty (CFSAUID in Statistics Canada's
// file).
func LoadPostalAreas(ctx context.Context, pool *pgxpool.Pool, r io.Reader, src Source, codeProperty string) (LoadResult, error) {
	if err := src.check(); err != nil {
		return LoadResult{}, err
	}
	result := LoadResult{}
	var err error
	if result.DataSetID, err = newDataSet(ctx, pool, "postal_areas", src); err != nil {
		return result, err
	}
	err = eachFeature(r, func(f feature) error {
		fsa := strings.ToUpper(property(f, codeProperty))
		if len(fsa) != 3 || FSA(fsa) != fsa || len(f.Geometry) == 0 {
			result.Skipped++
			return nil
		}
		if err := geodb.New(pool).AddPostalArea(ctx, geodb.AddPostalAreaParams{DataSetID: result.DataSetID, Fsa: fsa, Geojson: string(f.Geometry)}); err != nil {
			return fmt.Errorf("geo: adding postal area %s: %w", fsa, err)
		}
		result.Loaded++
		return nil
	})
	return result, dropIfFailed(ctx, pool, result.DataSetID, err)
}

// DistrictSet describes a set of boundaries being loaded.
type DistrictSet struct {
	Level       string // federal or provincial
	Province    string // for a provincial set
	NameEN      string
	NameFR      string
	EffectiveOn time.Time
	Source      Source
	// The properties holding each district's code and names. NameFR may
	// be the same as NameEN where a file has one name.
	CodeProperty, NameENProperty, NameFRProperty string
}

// LoadDistricts reads a set of electoral boundaries, one feature per
// riding. Loading the same set again (same level, province and date)
// replaces its ridings' names and shapes; ridings no longer in the file
// stay, so load a redistribution as a new set.
func LoadDistricts(ctx context.Context, pool *pgxpool.Pool, r io.Reader, set DistrictSet) (LoadResult, error) {
	if err := set.Source.check(); err != nil {
		return LoadResult{}, err
	}
	switch {
	case set.Level == "federal" && set.Province == "":
	case set.Level == "provincial" && ValidProvince(set.Province):
	default:
		return LoadResult{}, errors.New("geo: a set is federal, or provincial with a province")
	}
	if set.NameEN == "" || set.NameFR == "" || set.EffectiveOn.IsZero() || set.CodeProperty == "" || set.NameENProperty == "" || set.NameFRProperty == "" {
		return LoadResult{}, errors.New("geo: a set needs names in both languages, a date and the properties to read")
	}
	var province *string
	if set.Province != "" {
		province = &set.Province
	}
	result := LoadResult{}
	q := geodb.New(pool)
	var err error
	result.DataSetID, err = q.FindDistrictSet(ctx, geodb.FindDistrictSetParams{Level: set.Level, Province: province, EffectiveOn: set.EffectiveOn})
	if errors.Is(err, pgx.ErrNoRows) {
		result.DataSetID, err = q.NewDistrictSet(ctx, geodb.NewDistrictSetParams{
			Level: set.Level, Province: province, NameEn: set.NameEN, NameFr: set.NameFR, EffectiveOn: set.EffectiveOn,
			Source: set.Source.URL, Licence: set.Source.Licence,
		})
	}
	if err != nil {
		return result, fmt.Errorf("geo: recording the set: %w", err)
	}
	err = eachFeature(r, func(f feature) error {
		code, en, fr := property(f, set.CodeProperty), property(f, set.NameENProperty), property(f, set.NameFRProperty)
		if code == "" || en == "" || fr == "" || len(code) > 20 || len(en) > 200 || len(fr) > 200 || len(f.Geometry) == 0 {
			result.Skipped++
			return nil
		}
		if _, err := q.AddDistrict(ctx, geodb.AddDistrictParams{SetID: result.DataSetID, Code: code, NameEn: en, NameFr: fr, Geojson: string(f.Geometry)}); err != nil {
			return fmt.Errorf("geo: adding district %s: %w", code, err)
		}
		result.Loaded++
		return nil
	})
	return result, err
}
