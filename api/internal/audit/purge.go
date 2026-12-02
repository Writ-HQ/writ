package audit

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit/auditdb"
)

// PurgeBefore deletes the transaction's tenant's audit events recorded
// before a time, and says how many. Only the purge tool calls it, inside
// database.WithPurge; anywhere else the database refuses.
func PurgeBefore(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return auditdb.New(tx).PurgeAuditEventsBefore(ctx, before)
}
