package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

// The admin panel's system health (decision 0078): purge runs and the
// worker's modes are platform-scoped, written only as their rules allow,
// and every read of River's jobs and of workspaces' sends checks the
// caller is a platform administrator.
func TestSystemHealthIsLockedDown(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	admin := f.a.user.ID
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Superuser.Exec(context.Background(), "UPDATE users SET platform_admin = false WHERE id = $1", admin)
	})
	user := f.b.user.ID

	// A job of a kind no other test uses, naming tenant a.
	kind := "system_health_test_" + randomSuffix()
	var jobID int64
	if err := db.Superuser.QueryRow(ctx,
		`INSERT INTO river.river_job (args, kind, max_attempts, state, attempt, finalized_at)
		VALUES (jsonb_build_object('tenant_id', $1::text), $2, 3, 'discarded', 3, now()) RETURNING id`,
		f.a.tenant.ID, kind).Scan(&jobID); err != nil {
		t.Fatal(err)
	}

	t.Run("anyone but an administrator is refused", func(t *testing.T) {
		for _, q := range []string{
			"SELECT count(*) FROM platform_job_counts(now() - interval '1 day', now() - interval '7 days')",
			"SELECT count(*) FROM platform_jobs(ARRAY['discarded'], NULL, 10)",
			"SELECT count(*) FROM platform_job(1)",
			"SELECT count(*) FROM platform_email_health(now() - interval '30 days', now() - interval '7 days')",
			"SELECT CASE WHEN platform_worker_running() THEN 1 ELSE 0 END",
		} {
			err := inUser(t, user, func(tx pgx.Tx) error {
				var n int64
				return tx.QueryRow(ctx, q).Scan(&n)
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
	})

	t.Run("an administrator reads jobs without their arguments", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			list, err := jobs.PlatformList(ctx, tx, []string{jobs.StateDiscarded}, 0, 100)
			if err != nil {
				return err
			}
			var found bool
			for _, j := range list {
				if j.ID == jobID {
					found = true
					if j.TenantID != f.a.tenant.ID || j.TenantName != f.a.tenant.Name || j.Attempt != 3 {
						t.Errorf("job = %+v, want tenant a named and 3 attempts", j)
					}
				}
			}
			if !found {
				t.Error("the failed job is not listed")
			}
			counts, err := jobs.PlatformCounts(ctx, tx, time.Now().Add(-time.Hour), time.Now().Add(-7*24*time.Hour))
			if err != nil {
				return err
			}
			for _, c := range counts {
				if c.Kind == kind && (c.State != jobs.StateDiscarded || c.Jobs != 1 || c.LastDay != 1) {
					t.Errorf("count = %+v, want one discarded in the last day", c)
				}
			}
			target, err := jobs.PlatformJob(ctx, tx, jobID)
			if err != nil {
				return err
			}
			if target.Kind != kind || target.TenantID != f.a.tenant.ID {
				t.Errorf("target = %+v", target)
			}
			if _, err := jobs.PlatformJob(ctx, tx, -1); !errors.Is(err, jobs.ErrNoSuchJob) {
				t.Errorf("an unknown job: %v, want ErrNoSuchJob", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a job's retry or cancel is recorded with no target id", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id, metadata)
				VALUES ($1, 'job.retried', 'job', NULL, jsonb_build_object('job_id', $2::bigint))`, admin, jobID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			// A job with a target id, and a workspace without one.
			"INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id) VALUES ($1, 'job.retried', 'job', $1)",
			"INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id) VALUES ($1, 'workspace.suspended', 'tenant', NULL)",
		} {
			err := inUser(t, admin, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, q, admin)
				return err
			})
			requireSQLState(t, err, "23514")
		}
	})

	t.Run("only the purge tool records runs, once each", func(t *testing.T) {
		for _, pool := range []database.Beginner{db.App, db.Owner} {
			err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "INSERT INTO purge_runs (started_at) VALUES (now())")
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
		id, err := purge.StartRun(ctx, db.Owner, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := purge.FinishRun(ctx, db.Owner, id, time.Now(), purge.OutcomeSucceeded, purge.Purged{People: 2}); err != nil {
			t.Fatal(err)
		}
		if err := purge.FinishRun(ctx, db.Owner, id, time.Now(), purge.OutcomeFailed, purge.Purged{}); err == nil {
			t.Error("a run was finished twice")
		}
		err = database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM purge_runs WHERE id = $1", id)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)

		err = inUser(t, user, func(tx pgx.Tx) error {
			runs, err := purge.PlatformRuns(ctx, tx, 10)
			if err == nil && len(runs) != 0 {
				t.Errorf("someone not an administrator sees %d runs", len(runs))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = inUser(t, admin, func(tx pgx.Tx) error {
			runs, err := purge.PlatformRuns(ctx, tx, 100)
			if err != nil {
				return err
			}
			var found bool
			for _, r := range runs {
				if r.ID == id {
					found = true
					if r.Outcome != purge.OutcomeSucceeded || r.FinishedAt == nil || r.Counts["people"] != 2 {
						t.Errorf("run = %+v", r)
					}
				}
			}
			if !found {
				t.Error("the run is not listed")
			}
			last, err := purge.LastSucceeded(ctx, tx)
			if err == nil && last == nil {
				t.Error("no last run")
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("the worker records its modes, which only administrators read", func(t *testing.T) {
		if err := jobs.RecordWorkerModes(ctx, db.App, map[string]string{"email": "files", "malware_scanning": "off"}); err != nil {
			t.Fatal(err)
		}
		if err := jobs.RecordWorkerModes(ctx, db.App, map[string]string{"email": "a key=secret"}); err == nil {
			t.Error("a mode that is not a word was recorded")
		}
		err := inUser(t, admin, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM worker_modes")
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
		for who, id := range map[string]uuid.UUID{"someone": user, "an administrator": admin} {
			err := inUser(t, id, func(tx pgx.Tx) error {
				modes, err := jobs.WorkerModes(ctx, tx)
				if err != nil {
					return err
				}
				want := 0
				if id == admin {
					want = 2
				}
				if len(modes) != want {
					t.Errorf("%s sees %d modes, want %d", who, len(modes), want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("email health counts each workspace's sends, never an address", func(t *testing.T) {
		_, err := db.Superuser.Exec(ctx, `INSERT INTO automatic_sends (tenant_id, kind, occasion, user_id, email, language, status, sent_at, bounced_at, complained_at)
			VALUES ($1, 'case_quiet', 'one', $2, 'one@example.test', 'en', 'sent', now() - interval '2 days', now(), NULL),
			       ($1, 'case_quiet', 'two', $2, 'two@example.test', 'en', 'sent', now() - interval '20 days', NULL, now()),
			       ($1, 'case_quiet', 'old', $2, 'old@example.test', 'en', 'sent', now() - interval '40 days', now(), NULL)`,
			f.b.tenant.ID, f.b.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		err = inUser(t, admin, func(tx pgx.Tx) error {
			rows, err := messaging.EmailHealth(ctx, tx, time.Now().Add(-30*24*time.Hour), time.Now().Add(-7*24*time.Hour))
			if err != nil {
				return err
			}
			for _, r := range rows {
				if r.TenantID != f.b.tenant.ID {
					continue
				}
				want := messaging.WorkspaceEmail{
					TenantID: f.b.tenant.ID, TenantName: f.b.tenant.Name,
					Month: messaging.EmailCounts{Sent: 2, Bounced: 1, Complained: 1},
					Week:  messaging.EmailCounts{Sent: 1, Bounced: 1},
				}
				if r != want {
					t.Errorf("email health = %+v, want %+v", r, want)
				}
				return nil
			}
			t.Error("workspace b is not counted")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
