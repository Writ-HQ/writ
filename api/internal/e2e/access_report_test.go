package e2e

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// TestAccessReport: an owner or admin records an access report on a
// person, and the report can list the mailings the person was sent
// (decision 0042).
func TestAccessReport(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	riley := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Riley", "language": "en", "emails": []string{"riley@example.test"}})
	recordConsent(t, api, staff, tenant, riley.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	report := personPath(tenant, riley.Id) + "/access-report"

	// Only owners and admins, like any export.
	for _, p := range []person{staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodPost, report, nil), http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, admin, http.MethodPost, personPath(tenant, uuid.New())+"/access-report", nil), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, call(t, api, admin, http.MethodPost, report, nil), http.StatusNoContent)
	requireStatus(t, call(t, api, owner, http.MethodPost, report, nil), http.StatusNoContent)

	// Each is in the audit log, as who made it.
	var n int
	err := database.WithSystem(t.Context(), db.App, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'person.access_report' AND entity_id = $1
			AND actor_user_id IN ($2, $3)`, riley.Id, admin.id, owner.id).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("audited access reports = %d, want 2", n)
	}

	// Mailings the person was sent: none yet, then the town hall.
	mailings := personPath(tenant, riley.Id) + "/mailings"
	requireError(t, call(t, api, volunteer, http.MethodGet, mailings, nil), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, staff, http.MethodGet, mailings, nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.ReceivedMailingPage](t, rec).Data; len(got) != 0 {
		t.Errorf("before sending: %+v", got)
	}
	putMailSettings(t, api, admin, tenant)
	m := createMailing(t, api, staff, tenant, townHall)
	sendMailing(t, api, admin, tenant, m.Id)
	waitForMailing(t, api, staff, tenant, m.Id)
	rec = call(t, api, staff, http.MethodGet, mailings, nil)
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.ReceivedMailingPage](t, rec).Data
	if len(got) != 1 || got[0].MailingId != m.Id || got[0].Name != "Town hall" || got[0].Email != "riley@example.test" ||
		got[0].Language != oapi.ReceivedMailingLanguageEn || got[0].Status != oapi.ReceivedMailingStatusSent || got[0].SentAt == nil {
		t.Errorf("mailings = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodGet, mailings+"?limit=0", nil), http.StatusBadRequest, apierror.BadRequest)

	// Another workspace sees none of it.
	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	requireError(t, call(t, api, outsider, http.MethodPost, report, nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, personPath(other.Id, riley.Id)+"/access-report", nil),
		http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, outsider, http.MethodGet, personPath(other.Id, riley.Id)+"/mailings", nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.ReceivedMailingPage](t, rec).Data; len(got) != 0 {
		t.Errorf("another workspace sees %+v", got)
	}
}
