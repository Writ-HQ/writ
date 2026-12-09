package contacts

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// PersonForWebhook returns a live person as GET .../people/{id} shows
// them, for a webhook endpoint that asked for personal data (decision
// 0059), and false when there is no such live person. It runs in the
// worker's transaction for the person's tenant; the endpoint's owner chose
// to send this.
func PersonForWebhook(ctx context.Context, tx pgx.Tx, id uuid.UUID) (oapi.Person, bool, error) {
	q := contactsdb.New(tx)
	row, err := q.GetPerson(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return oapi.Person{}, false, nil
	}
	if err != nil {
		return oapi.Person{}, false, fmt.Errorf("contacts: reading a person for a webhook: %w", err)
	}
	p, err := loadOne(ctx, q, row)
	if err != nil {
		return oapi.Person{}, false, fmt.Errorf("contacts: reading a person for a webhook: %w", err)
	}
	return toAPIPerson(p), true, nil
}
