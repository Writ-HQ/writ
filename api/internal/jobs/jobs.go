// Package jobs runs slow or external work in the background with River
// (decision 0019). Modules enqueue a job in the same transaction as the
// change that needs it, through an Inserter, and cmd/worker works them.
//
// River's tables live in their own schema, Schema. A job's arguments must
// never hold personal data: they name a tenant, the user who caused the
// job, and ids. A worker reads everything else inside
// database.WithTenant, as that user.
package jobs

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/errreport"
)

// Schema is where River's tables are (migration 00019).
const Schema = "river"

// Inserter is how a module enqueues a job inside its own transaction, so
// that the job exists if and only if the change that needs it commits.
// *river.Client[pgx.Tx] implements it.
type Inserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// Migrate applies River's own migrations to Schema. It runs as the owner
// role, after the goose migrations that create the schema.
func Migrate(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) ([]int, error) {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Schema: Schema, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("jobs: preparing River's migrations: %w", err)
	}
	result, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return nil, fmt.Errorf("jobs: applying River's migrations: %w", err)
	}
	applied := make([]int, len(result.Versions))
	for i, v := range result.Versions {
		applied[i] = v.Version
	}
	return applied, nil
}

// NewInserter returns a River client that only inserts jobs, for the API.
// pool is the application pool.
func NewInserter(pool *pgxpool.Pool, logger *slog.Logger) (*river.Client[pgx.Tx], error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Schema: Schema, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("jobs: creating the inserter: %w", err)
	}
	return client, nil
}

// NewWorker returns a River client that works the default queue with up to
// concurrency jobs at once, using workers, and inserts the periodic jobs on
// their schedules. pool is the application pool. reporter receives the
// jobs' panics and final failures.
func NewWorker(pool *pgxpool.Pool, workers *river.Workers, concurrency int, logger *slog.Logger, reporter errreport.Reporter, periodic ...*river.PeriodicJob) (*river.Client[pgx.Tx], error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema:       Schema,
		Logger:       logger,
		Workers:      workers,
		PeriodicJobs: periodic,
		ErrorHandler: errorReporter{reporter: reporter},
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: concurrency}},
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: creating the worker: %w", err)
	}
	return client, nil
}
