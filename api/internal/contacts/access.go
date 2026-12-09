package contacts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// RecordAccessReport records, in the audit log, that an owner or admin
// gathered everything Writ holds about a person, to answer that person's
// request for access to their personal information (decision 0042). It
// is the report's door: the web app calls it before it reads the rest,
// and shows nothing if it is refused. Owners and admins only, like any
// export (export.manage).
func (s *Service) RecordAccessReport(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.ExportManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if _, err := contactsdb.New(tx).GetPerson(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "person.access_report", EntityType: "person", EntityID: id,
		})
	})
	return wrap("recording an access report", err)
}
