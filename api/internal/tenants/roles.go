package tenants

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// ActiveRoles returns the roles of those of the users who are active
// members of the tenant of tx; anyone else is left out. tx must come from
// database.WithTenant. Other modules use it to check that someone they
// are about to name, such as a case's assignee, is on the team, without
// reading memberships themselves.
func ActiveRoles(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]Role, error) {
	out := make(map[uuid.UUID]Role, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := tenantsdb.New(tx).ActiveRolesOf(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("tenants: reading members' roles: %w", err)
	}
	for _, row := range rows {
		out[row.UserID] = Role(row.Role)
	}
	return out, nil
}

// KindOf returns the kind of the tenant of tx, which must come from
// database.WithTenant. Background jobs use it, since they have no
// Membership; a tenant's kind never changes.
func KindOf(ctx context.Context, tx pgx.Tx) (Kind, error) {
	kind, err := tenantsdb.New(tx).CurrentTenantKind(ctx)
	if err != nil {
		return "", fmt.Errorf("tenants: reading the tenant's kind: %w", err)
	}
	return Kind(kind), nil
}
