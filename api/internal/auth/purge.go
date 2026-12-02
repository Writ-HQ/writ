package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
)

// PurgeSecurityEventsBefore deletes every user's security events recorded
// before a time, and says how many. Only the purge tool calls it, inside
// database.WithPurge; anywhere else the database refuses.
func PurgeSecurityEventsBefore(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return authdb.New(tx).PurgeSecurityEventsBefore(ctx, before)
}
