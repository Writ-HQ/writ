package contacts

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// PlatformPeopleCount counts a workspace's live people, for the admin
// panel (decision 0076): a count, never who. tx must come from
// database.WithUser for a platform administrator; the database refuses
// anyone else (SQLSTATE 42501).
func PlatformPeopleCount(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (int64, error) {
	n, err := contactsdb.New(tx).PlatformPeopleCount(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("contacts: counting a workspace's people: %w", err)
	}
	return n, nil
}
