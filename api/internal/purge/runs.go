package purge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
)

// Each run of the retention purge is recorded in purge_runs, which this
// module owns (decision 0079), so the admin panel can say when it last
// finished. Counts only.

// Outcomes of a run.
const (
	OutcomeRunning   = "running"
	OutcomeSucceeded = "succeeded"
	OutcomeFailed    = "failed"
)

// Counts names each of the run's counts, for purge_runs and the admin
// panel, which words each name.
func (p Purged) Counts() map[string]int64 {
	return map[string]int64{
		"tenants":               int64(p.Tenants),
		"people":                p.People,
		"cases":                 p.Cases,
		"documents":             p.Documents,
		"emails":                p.Emails,
		"import_files":          p.ImportFiles,
		"signups":               p.Signups,
		"conversations":         p.Conversations,
		"posts":                 p.Posts,
		"organisations":         p.Organisations,
		"activities":            p.Activities,
		"tasks":                 p.Tasks,
		"memberships":           p.Memberships,
		"volunteering":          p.Volunteering,
		"petitions":             p.Petitions,
		"pictures":              p.Pictures,
		"webhook_deliveries":    p.WebhookDeliveries,
		"api_key_uses":          p.APIKeyUses,
		"audit_events":          p.AuditEvents,
		"security_events":       p.SecurityEvents,
		"account_sign_ups":      p.AccountSignUps,
		"workspace_invitations": p.WorkspaceInvitations,
		"error_events":          p.ErrorEvents,
		"error_groups":          p.ErrorGroups,
	}
}

// StartRun records that a retention run began at now, and returns its id
// for FinishRun. db must connect as writ_owner.
func StartRun(ctx context.Context, db database.Beginner, now time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	err := database.WithPurge(ctx, db, uuid.Nil, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO purge_runs (started_at) VALUES ($1) RETURNING id", now).Scan(&id)
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("purge: recording the run's start: %w", err)
	}
	return id, nil
}

// FinishRun records how run id ended at now: succeeded or failed, with
// what it removed (a failed run's counts are what it removed before it
// stopped).
func FinishRun(ctx context.Context, db database.Beginner, id uuid.UUID, now time.Time, outcome string, purged Purged) error {
	if outcome != OutcomeSucceeded && outcome != OutcomeFailed {
		return fmt.Errorf("purge: %q is not how a run ends", outcome)
	}
	counts, err := json.Marshal(purged.Counts())
	if err != nil {
		return fmt.Errorf("purge: encoding the run's counts: %w", err)
	}
	err = database.WithPurge(ctx, db, uuid.Nil, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			"UPDATE purge_runs SET finished_at = $2, outcome = $3, counts = $4 WHERE id = $1 AND outcome = 'running'",
			id, now, outcome, counts)
		if err == nil && tag.RowsAffected() != 1 {
			err = errors.New("no such running run")
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("purge: recording the run's end: %w", err)
	}
	return nil
}

// Run is one run of the retention purge, as the admin panel shows it.
type Run struct {
	ID         uuid.UUID
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    string
	Counts     map[string]int64
}

// PlatformRuns returns the latest limit runs, newest first. tx must come
// from database.WithUser for a platform administrator: row-level security
// shows anyone else none.
func PlatformRuns(ctx context.Context, tx pgx.Tx, limit int) ([]Run, error) {
	rows, err := tx.Query(ctx, "SELECT id, started_at, finished_at, outcome, counts FROM purge_runs ORDER BY started_at DESC LIMIT $1", limit)
	if err != nil {
		return nil, fmt.Errorf("purge: listing runs: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) {
		var run Run
		var counts []byte
		if err := r.Scan(&run.ID, &run.StartedAt, &run.FinishedAt, &run.Outcome, &counts); err != nil {
			return run, err
		}
		return run, json.Unmarshal(counts, &run.Counts)
	})
	if err != nil {
		return nil, fmt.Errorf("purge: listing runs: %w", err)
	}
	return out, nil
}

// LastSucceeded is when a retention run last finished well, or nil.
func LastSucceeded(ctx context.Context, tx pgx.Tx) (*time.Time, error) {
	var last *time.Time
	if err := tx.QueryRow(ctx, "SELECT max(finished_at) FROM purge_runs WHERE outcome = 'succeeded'").Scan(&last); err != nil {
		return nil, fmt.Errorf("purge: finding the last run: %w", err)
	}
	return last, nil
}
