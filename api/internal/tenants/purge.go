package tenants

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// AllIDs returns the id of every tenant. Only the purge tool calls it,
// inside database.WithPurge; anywhere else it returns only the tenants
// the transaction's user belongs to.
func AllIDs(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, error) {
	return tenantsdb.New(tx).ListAllTenantIDs(ctx)
}
