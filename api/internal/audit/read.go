package audit

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit/auditdb"
)

// Filter narrows a page of the audit log; zero values filter nothing.
type Filter struct {
	ActorID    uuid.UUID
	EntityType string
	EntityID   uuid.UUID
}

// List returns up to limit events of the tenant of tx, newest first,
// after the event with id after (uuid.Nil for the first page). tx must
// come from database.WithTenant; the caller checks who may read them.
func List(ctx context.Context, tx pgx.Tx, f Filter, after uuid.UUID, limit int) ([]auditdb.AuditLog, error) {
	var entityType *string
	if f.EntityType != "" {
		entityType = &f.EntityType
	}
	rows, err := auditdb.New(tx).ListAuditPage(ctx, auditdb.ListAuditPageParams{
		Actor:      uuid.NullUUID{UUID: f.ActorID, Valid: f.ActorID != uuid.Nil},
		EntityType: entityType,
		EntityID:   uuid.NullUUID{UUID: f.EntityID, Valid: f.EntityID != uuid.Nil},
		After:      uuid.NullUUID{UUID: after, Valid: after != uuid.Nil},
		PageSize:   int32(limit), //nolint:gosec // the caller keeps it small
	})
	if err != nil {
		return nil, fmt.Errorf("audit: listing events: %w", err)
	}
	return rows, nil
}
