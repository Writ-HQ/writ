package geo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ScanInterval is how often every tenant's new and changed households are
// placed. A household added now shows on the map and in its riding within
// this time.
const ScanInterval = 10 * time.Minute

// scanMargin is how far before the last scan's start the next one looks,
// for households changed in transactions still open when it started.
const scanMargin = 5 * time.Minute

// placePage is how many households one transaction places.
const placePage = 200

// ScanArgs starts placing households in every tenant.
type ScanArgs struct{}

// Kind is the job's name.
func (ScanArgs) Kind() string { return "geo.scan" }

// InsertOpts keeps one scan at a time.
func (ScanArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: ScanInterval}}
}

// ScanJob runs the scan every ScanInterval, and when the worker starts.
func ScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(ScanInterval), func() (river.JobArgs, *river.InsertOpts) {
		return ScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// ScanWorker queues a place job for each live tenant.
type ScanWorker struct {
	river.WorkerDefaults[ScanArgs]
	DB database.Beginner
}

// Work queues the tenants' jobs, at most one waiting for each.
func (w *ScanWorker) Work(ctx context.Context, _ *river.Job[ScanArgs]) error {
	var ids []uuid.UUID
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		ids, err = tenants.LiveTenants(ctx, tx)
		return err
	})
	if err != nil {
		return fmt.Errorf("geo: listing tenants: %w", err)
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, id := range ids {
		if _, err := client.Insert(ctx, PlaceArgs{TenantID: id}, nil); err != nil {
			return fmt.Errorf("geo: queueing a tenant's places: %w", err)
		}
	}
	return nil
}

// PlaceArgs places one tenant's new and changed households.
type PlaceArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
}

// Kind is the job's name.
func (PlaceArgs) Kind() string { return "geo.place" }

// InsertOpts keeps one such job waiting or running for each tenant.
func (PlaceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
	}}}
}

// PlaceWorker places households.
type PlaceWorker struct {
	river.WorkerDefaults[PlaceArgs]
	DB       database.Beginner
	Geocoder Geocoder
}

// Timeout allows a tenant's first pass, or one after new reference data,
// to place every household.
func (w *PlaceWorker) Timeout(*river.Job[PlaceArgs]) time.Duration { return time.Hour }

// Work looks at the tenant's households changed since its last scan, or
// at all of them when reference data arrived since, and places each whose
// address is not the one it was last placed from. Each page commits on
// its own; the scan's progress is saved at the end, so a job that stops
// halfway starts again from where the last one finished.
func (w *PlaceWorker) Work(ctx context.Context, job *river.Job[PlaceArgs]) error {
	_, err := Place(ctx, w.DB, w.Geocoder, job.Args.TenantID)
	return err
}

// Place runs one scan of a tenant and says how many households it placed
// (or found nothing to place for).
func Place(ctx context.Context, db database.Beginner, g Geocoder, tenantID uuid.UUID) (int, error) {
	var started, dataAt, since time.Time
	full := false
	err := database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		var err error
		if started, err = q.Now(ctx); err != nil {
			return err
		}
		if dataAt, err = q.DataChangedAt(ctx); err != nil {
			return err
		}
		scan, err := q.GetPlaceScan(ctx)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			full = true
		case err != nil:
			return err
		default:
			full = dataAt.After(scan.DataSeenAt)
			since = scan.HouseholdsSeenUntil.Add(-scanMargin)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("geo: starting a scan: %w", err)
	}
	if full {
		since = time.Unix(0, 0)
	}

	placed := 0
	var afterUpdated time.Time
	var afterID uuid.UUID
	for {
		var page []contacts.AddressedHousehold
		err := database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
			var err error
			page, err = contacts.HouseholdsChangedSince(ctx, tx, since, afterUpdated, afterID, placePage)
			if err != nil || len(page) == 0 {
				return err
			}
			n, err := placeAll(ctx, tx, g, page, full)
			placed += n
			return err
		})
		if err != nil {
			return placed, fmt.Errorf("geo: placing households: %w", err)
		}
		if len(page) < placePage {
			break
		}
		last := page[len(page)-1]
		afterUpdated, afterID = last.UpdatedAt, last.ID
	}

	err = database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
		return geodb.New(tx).SavePlaceScan(ctx, geodb.SavePlaceScanParams{HouseholdsSeenUntil: started, DataSeenAt: dataAt})
	})
	if err != nil {
		return placed, fmt.Errorf("geo: saving a scan: %w", err)
	}
	return placed, nil
}

// placeAll places the households of one page whose address changed since
// they were placed (all of them when full), inside tx.
func placeAll(ctx context.Context, tx pgx.Tx, g Geocoder, page []contacts.AddressedHousehold, full bool) (int, error) {
	q := geodb.New(tx)
	ids := make([]uuid.UUID, len(page))
	for i, h := range page {
		ids[i] = h.ID
	}
	rows, err := q.PointHashes(ctx, ids)
	if err != nil {
		return 0, err
	}
	known := make(map[uuid.UUID][]byte, len(rows))
	for _, r := range rows {
		known[r.HouseholdID] = r.AddressHash
	}
	n := 0
	for _, h := range page {
		hash := AddressHash(h.Address)
		if !full && bytes.Equal(known[h.ID], hash) {
			continue
		}
		p, err := g.Place(ctx, tx, h.Address)
		if err != nil {
			return n, err
		}
		params := geodb.SetHouseholdPointParams{HouseholdID: h.ID, Accuracy: string(p.Accuracy), AddressHash: hash, DataSetID: p.DataSetID}
		if p.Accuracy != AccuracyNone {
			params.Lon, params.Lat = pgtype.Float8{Float64: p.Lon, Valid: true}, pgtype.Float8{Float64: p.Lat, Valid: true}
		}
		if err := q.SetHouseholdPoint(ctx, params); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
