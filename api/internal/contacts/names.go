package contacts

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// PersonName is how other modules show a person: names are personal data,
// never log them.
type PersonName struct {
	ID        uuid.UUID
	FirstName string
	LastName  string
}

// Names returns the people among ids who exist in the tenant of tx and
// have not been deleted; anyone else is left out. tx must come from
// database.WithTenant. It is how other modules, such as cases, check and
// show people without reading this module's tables.
func Names(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]PersonName, error) {
	out := make(map[uuid.UUID]PersonName, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := contactsdb.New(tx).ListNamesOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading names: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = PersonName{ID: row.ID, FirstName: row.FirstName, LastName: row.LastName}
	}
	return out, nil
}
