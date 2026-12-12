package tenants

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// WorkspaceCount is how many live workspaces have one kind and billing
// status, for the admin panel (decision 0075).
type WorkspaceCount struct {
	Kind          Kind
	BillingStatus string
	Workspaces    int64
	// CreatedSince counts those created since the time asked about;
	// TrialsEnding those whose trial ends before the time asked about.
	CreatedSince int64
	TrialsEnding int64
}

// PlatformCounts counts workspaces by kind and billing status. tx must
// come from database.WithUser for a platform administrator; the database
// refuses anyone else (SQLSTATE 42501).
func PlatformCounts(ctx context.Context, tx pgx.Tx, since, until time.Time) ([]WorkspaceCount, error) {
	rows, err := tenantsdb.New(tx).PlatformWorkspaceCounts(ctx, tenantsdb.PlatformWorkspaceCountsParams{Since: since, Until: until})
	if err != nil {
		return nil, fmt.Errorf("tenants: counting workspaces: %w", err)
	}
	out := make([]WorkspaceCount, len(rows))
	for i, r := range rows {
		out[i] = WorkspaceCount{
			Kind: Kind(r.Kind), BillingStatus: r.BillingStatus, Workspaces: r.Workspaces,
			CreatedSince: r.CreatedSince, TrialsEnding: r.TrialsEnding,
		}
	}
	return out, nil
}

// WorkspaceName is a workspace as the admin panel names it.
type WorkspaceName struct {
	ID   uuid.UUID
	Name string
	Kind Kind
}

// PlatformNames names the given workspaces, deleted ones included. tx
// must come from database.WithUser for a platform administrator.
func PlatformNames(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]WorkspaceName, error) {
	out := make(map[uuid.UUID]WorkspaceName, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tenantsdb.New(tx).PlatformTenantNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("tenants: naming workspaces: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = WorkspaceName{ID: r.ID, Name: r.Name, Kind: Kind(r.Kind)}
	}
	return out, nil
}
