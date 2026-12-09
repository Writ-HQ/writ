package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/database/dbtest"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/jobs"
)

var db *dbtest.DB

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m, &db)) }

type pingArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
}

func (pingArgs) Kind() string { return "test.ping" }

type pingWorker struct {
	river.WorkerDefaults[pingArgs]
	done chan uuid.UUID
}

func (w *pingWorker) Work(_ context.Context, job *river.Job[pingArgs]) error {
	w.done <- job.Args.TenantID
	return nil
}

func countJobs(t *testing.T, tenantID uuid.UUID) int {
	t.Helper()
	var n int
	err := db.App.QueryRow(t.Context(), "SELECT count(*) FROM river.river_job WHERE args->>'tenant_id' = $1", tenantID.String()).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A job exists if and only if the change that enqueued it commits, and the
// worker, connected as writ_app like the API, works it.
func TestJobsGoWithTheirTransaction(t *testing.T) {
	ctx := t.Context()
	logger := slog.New(slog.DiscardHandler)
	inserter, err := jobs.NewInserter(db.App, logger)
	if err != nil {
		t.Fatal(err)
	}
	tenant, user := uuid.New(), uuid.New()

	errRollBack := errors.New("roll back")
	err = database.WithTenant(ctx, db.App, tenant, user, func(tx pgx.Tx) error {
		if _, err := inserter.InsertTx(ctx, tx, pingArgs{TenantID: tenant}, nil); err != nil {
			return err
		}
		return errRollBack
	})
	if !errors.Is(err, errRollBack) {
		t.Fatal(err)
	}
	if n := countJobs(t, tenant); n != 0 {
		t.Fatalf("a rolled-back transaction left %d jobs", n)
	}

	err = database.WithTenant(ctx, db.App, tenant, user, func(tx pgx.Tx) error {
		_, err := inserter.InsertTx(ctx, tx, pingArgs{TenantID: tenant}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := countJobs(t, tenant); n != 1 {
		t.Fatalf("a committed transaction left %d jobs, want 1", n)
	}

	workers := river.NewWorkers()
	w := &pingWorker{done: make(chan uuid.UUID, 1)}
	river.AddWorker(workers, w)
	client, err := jobs.NewWorker(db.App, workers, 2, logger, errreport.Nop{})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	}()
	select {
	case got := <-w.done:
		if got != tenant {
			t.Errorf("worked a job for %s, want %s", got, tenant)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the job was not worked")
	}
}

// River's tables are the only ones writ_app may delete from.
func TestOnlyRiversSchemaAllowsDeletes(t *testing.T) {
	var canDelete bool
	err := db.App.QueryRow(t.Context(), "SELECT has_table_privilege('writ_app', 'river.river_job', 'DELETE')").Scan(&canDelete)
	if err != nil || !canDelete {
		t.Errorf("writ_app may delete from river.river_job: %v, %v", canDelete, err)
	}
	err = db.App.QueryRow(t.Context(), `
		SELECT bool_or(has_table_privilege('writ_app', format('public.%I', c.relname), 'DELETE'))
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r'`).Scan(&canDelete)
	if err != nil || canDelete {
		t.Errorf("writ_app may delete from a table in public: %v, %v", canDelete, err)
	}
}
