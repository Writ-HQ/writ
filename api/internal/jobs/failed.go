package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// FailedSince counts the jobs that gave up (River's discarded state) at
// or after since, for the admin panel (decision 0075). River's tables
// sit outside row-level security, so the caller checks who is asking.
// Counts only: a job's arguments name tenants and records.
func FailedSince(ctx context.Context, tx pgx.Tx, since time.Time) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, "SELECT count(*) FROM river.river_job WHERE state = 'discarded' AND finalized_at >= $1", since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("jobs: counting failed jobs: %w", err)
	}
	return n, nil
}
