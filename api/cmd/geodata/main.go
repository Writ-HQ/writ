// Command geodata loads open data for placing households on a map and in
// ridings (docs/decisions/0075): address points, postal areas and
// electoral boundaries. Runbook: docs/runbooks/geodata.md.
//
//	geodata addresses -file oda_ON.csv [-province ON] -name TEXT -source URL -licence TEXT [-published 2024-06-01]
//	    address points from Statistics Canada's Open Database of Addresses,
//	    or a CSV of OpenStreetMap address points with the columns
//	    latitude, longitude, addr:housenumber, addr:street, addr:city,
//	    addr:province and addr:postcode
//	geodata postal-areas -file fsa.geojsonseq [-code-property CFSAUID] -name TEXT -source URL -licence TEXT
//	    the boundaries of the postal codes' first three characters
//	geodata districts -file fed.geojsonseq -level federal|provincial [-province XX]
//	    -name-en TEXT -name-fr TEXT -effective 2025-04-28
//	    -code-property P -name-en-property P -name-fr-property P -source URL -licence TEXT
//	    a set of electoral boundaries
//	geodata list
//	    every loaded set of addresses and postal areas, with its id
//	geodata remove -data-set ID
//	    deletes one set of addresses or postal areas and its rows
//
// A load that fails partway deletes the set it started, so it can be run
// again whole.
//
// Boundary files are GeoJSON (one feature per line, or a collection) in
// longitude and latitude; convert shapefiles with
// ogr2ogr -f GeoJSONSeq -t_srs EPSG:4326 out.geojsonseq in.shp.
//
// -file is a path or an https address, and may be a .zip: the largest
// .csv or GeoJSON file in it is read. The one-off task in AWS reads
// Statistics Canada's own downloads, and presigned links to converted
// files, this way.
//
// It connects with DATABASE_URL, which must be writ_owner: the reference
// tables accept changes from no other role. Nothing it reads is personal
// data. The job that places households places them all again after a load.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/geo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "geodata:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage: geodata addresses|postal-areas|districts -file PATH ..., list, or remove -data-set ID (see docs/runbooks/geodata.md)")

// command is one subcommand's parsed flags.
type command struct {
	kind                          string
	file, province, name, source  string
	licence, published            string
	codeProperty, nameENProperty  string
	nameFRProperty, level, nameEN string
	nameFR, effective             string
	dataSet                       string
}

func parse(args []string) (command, error) {
	if len(args) == 0 {
		return command{}, errUsage
	}
	c := command{kind: args[0]}
	flags := flag.NewFlagSet(c.kind, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.file, "file", "", "the file to read")
	flags.StringVar(&c.source, "source", "", "where the file came from (a URL)")
	flags.StringVar(&c.licence, "licence", "", "the licence it is published under")
	switch c.kind {
	case "list":
		if len(args) != 1 {
			return command{}, errUsage
		}
		return c, nil
	case "remove":
		flags.StringVar(&c.dataSet, "data-set", "", "the id of the data set to delete")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || uuid.Validate(c.dataSet) != nil {
			return command{}, errUsage
		}
		return c, nil
	case "addresses":
		flags.StringVar(&c.name, "name", "", "a name for the data set")
		flags.StringVar(&c.province, "province", "", "the province of rows without one")
		flags.StringVar(&c.published, "published", "", "when the data was published (YYYY-MM-DD)")
	case "postal-areas":
		flags.StringVar(&c.name, "name", "", "a name for the data set")
		flags.StringVar(&c.codeProperty, "code-property", "CFSAUID", "the property holding the three characters")
		flags.StringVar(&c.published, "published", "", "when the data was published (YYYY-MM-DD)")
	case "districts":
		flags.StringVar(&c.level, "level", "", "federal or provincial")
		flags.StringVar(&c.province, "province", "", "the province, for a provincial set")
		flags.StringVar(&c.nameEN, "name-en", "", "the set's name in English")
		flags.StringVar(&c.nameFR, "name-fr", "", "the set's name in French")
		flags.StringVar(&c.effective, "effective", "", "when the boundaries took effect (YYYY-MM-DD)")
		flags.StringVar(&c.codeProperty, "code-property", "", "the property holding a riding's code")
		flags.StringVar(&c.nameENProperty, "name-en-property", "", "the property holding its English name")
		flags.StringVar(&c.nameFRProperty, "name-fr-property", "", "the property holding its French name")
	default:
		return command{}, errUsage
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || c.file == "" {
		return command{}, errUsage
	}
	return c, nil
}

func date(name, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, fmt.Errorf("-%s must be a date as YYYY-MM-DD", name)
	}
	return &t, nil
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	c, err := parse(args)
	if err != nil {
		return err
	}
	url := getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	if c.kind == "list" || c.kind == "remove" {
		pool, err := database.Open(ctx, url)
		if err != nil {
			return err
		}
		defer pool.Close()
		return manage(ctx, pool, c, out)
	}
	f, err := open(ctx, c.file, nil)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read only
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	var result geo.LoadResult
	switch c.kind {
	case "addresses", "postal-areas":
		published, err := date("published", c.published)
		if err != nil {
			return err
		}
		src := geo.Source{Name: c.name, URL: c.source, Licence: c.licence, PublishedOn: published}
		if c.kind == "addresses" {
			result, err = geo.LoadAddresses(ctx, pool, f, src, strings.ToUpper(c.province))
		} else {
			result, err = geo.LoadPostalAreas(ctx, pool, f, src, c.codeProperty)
		}
		if err != nil {
			return err
		}
	case "districts":
		effective, err := date("effective", c.effective)
		if err != nil {
			return err
		}
		if effective == nil {
			return errors.New("-effective is required")
		}
		result, err = geo.LoadDistricts(ctx, pool, f, geo.DistrictSet{
			Level: c.level, Province: strings.ToUpper(c.province), NameEN: c.nameEN, NameFR: c.nameFR, EffectiveOn: *effective,
			Source:       geo.Source{Name: c.nameEN, URL: c.source, Licence: c.licence},
			CodeProperty: c.codeProperty, NameENProperty: c.nameENProperty, NameFRProperty: c.nameFRProperty,
		})
		if err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(out, "%s: loaded %d, skipped %d, into %s\n", c.kind, result.Loaded, result.Skipped, result.DataSetID)
	return nil
}

// manage runs list and remove.
func manage(ctx context.Context, pool *pgxpool.Pool, c command, out io.Writer) error {
	if c.kind == "remove" {
		if err := geo.RemoveDataSet(ctx, pool, uuid.MustParse(c.dataSet)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "removed %s\n", c.dataSet)
		return nil
	}
	sets, err := geo.DataSets(ctx, pool)
	if err != nil {
		return err
	}
	for _, s := range sets {
		_, _ = fmt.Fprintf(out, "%s\t%s\t%d rows\t%s\t%s\n", s.ID, s.Kind, s.Rows, s.CreatedAt.UTC().Format(time.DateTime), s.Name)
	}
	return nil
}
