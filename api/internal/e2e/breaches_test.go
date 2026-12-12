package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func breachesPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/breaches"
}

func breachPath(tenantID, breachID uuid.UUID) string {
	return breachesPath(tenantID) + "/" + breachID.String()
}

func reportBreach(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Breach {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, breachesPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Breach](t, rec)
}

func changeBreach(t *testing.T, api http.Handler, as person, tenantID, breachID uuid.UUID, body map[string]any) oapi.Breach {
	t.Helper()
	rec := call(t, api, as, http.MethodPatch, breachPath(tenantID, breachID), body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Breach](t, rec)
}

func breachHistory(t *testing.T, api http.Handler, as person, tenantID, breachID uuid.UUID) []string {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, breachPath(tenantID, breachID)+"/events", nil)
	requireStatus(t, rec, http.StatusOK)
	var out []string
	for _, e := range decode[oapi.BreachEventList](t, rec).Data {
		entry := string(e.Action)
		if len(e.Parts) > 0 {
			ps := make([]string, len(e.Parts))
			for i, p := range e.Parts {
				ps[i] = string(p)
			}
			entry += ":" + strings.Join(ps, ",")
		}
		if e.Actor == nil {
			entry += " by no one"
		}
		out = append(out, entry)
	}
	return out
}

// breachNotices counts the jobs that email the owners about a breach.
func breachNotices(t *testing.T, breachID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT count(*) FROM river.river_job WHERE kind = 'breach.reported_notice' AND args->>'breach_id' = $1",
		breachID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBreaches(t *testing.T) {
	api := newAPI(t, auth.Options{})
	api.SetCaseClock(time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC))
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Anyone may report one; what is checked.
	for field, body := range map[string]map[string]any{
		"title":         {"title": " ", "discovered_on": "2026-12-11"},
		"discovered_on": {"title": "x", "discovered_on": "1999-01-01"},
		"occurred_to":   {"title": "x", "discovered_on": "2026-12-11", "occurred_from": "2026-12-10", "occurred_to": "2026-12-09"},
	} {
		e := requireError(t, call(t, api, staff, http.MethodPost, breachesPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if e.Details == nil || len(*e.Details) != 1 || (*e.Details)[0].Field == nil || *(*e.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, e.Details)
		}
	}
	laptop := reportBreach(t, api, volunteer, tenant, map[string]any{
		"title": "Laptop with an export left on a bus", "circumstances": "A volunteer's laptop was lost.",
		"discovered_on": "2026-12-11", "occurred_from": "2026-12-10",
	})
	if laptop.Number != 1 || laptop.Status != oapi.BreachStatusOpen || laptop.ReportedBy == nil || laptop.ReportedBy.Id != volunteer.id ||
		laptop.RealRisk != nil || len(laptop.Information) != 0 || laptop.DiscoveredOn.String() != "2026-12-11" {
		t.Errorf("reported = %+v", laptop)
	}
	if n := breachNotices(t, laptop.Id); n != 1 {
		t.Errorf("%d notices to the owners, want 1", n)
	}
	wrongList := reportBreach(t, api, staff, tenant, map[string]any{"title": "Mailing sent to the wrong list", "discovered_on": "2026-12-12"})
	if wrongList.Number != 2 {
		t.Errorf("second number = %d", wrongList.Number)
	}

	// Only owners see and work them.
	for _, p := range []person{admin, staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, breachesPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodGet, breachPath(tenant, laptop.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodPatch, breachPath(tenant, laptop.Id), map[string]any{"real_risk": false}), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodPost, breachPath(tenant, laptop.Id)+"/close", nil), http.StatusForbidden, apierror.PermissionDenied)
	}
	// Another workspace's breach is not there.
	other := newTeamOfKind(t, api, "Example Business", oapi.TenantKindBusiness)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, breachPath(other.tenant.Id, laptop.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodGet, breachPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)

	// The list: open first, latest first.
	rec := call(t, api, owner, http.MethodGet, breachesPath(tenant)+"?limit=1", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.BreachPage](t, rec)
	if len(page.Data) != 1 || page.Data[0].Id != wrongList.Id || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	rec = call(t, api, owner, http.MethodGet, breachesPath(tenant)+"?limit=1&cursor="+*page.Page.NextCursor, nil)
	requireStatus(t, rec, http.StatusOK)
	if page = decode[oapi.BreachPage](t, rec); len(page.Data) != 1 || page.Data[0].Id != laptop.Id || page.Page.NextCursor != nil {
		t.Fatalf("second page = %+v", page)
	}

	// Who is affected: the export that leaked, and what it held.
	export := askForExport(t, api, owner, tenant, map[string]any{})
	requireError(t, call(t, api, owner, http.MethodPatch, breachPath(tenant, laptop.Id), map[string]any{"export_id": uuid.New()}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	b := changeBreach(t, api, owner, tenant, laptop.Id, map[string]any{
		"export_id": export.Id, "information": []string{"health", "names", "contact_details"}, "people_count": 120,
		"information_notes": "Names, emails and some dietary notes.",
	})
	if b.Export == nil || b.Export.Id != export.Id || b.Export.CreatedBy == nil || b.Export.CreatedBy.Id != owner.id ||
		!slices.Equal(b.Information, []oapi.BreachInformation{"names", "contact_details", "health"}) ||
		b.PeopleCount == nil || *b.PeopleCount != 120 || b.PeopleCountExact {
		t.Errorf("affected = %+v", b)
	}
	for field, body := range map[string]map[string]any{
		"information":   {"information": []string{"shoe_size"}},
		"contact_email": {"contact_email": "not an address"},
		"clear":         {"people_count": 3, "clear": []string{"people_count"}},
	} {
		requireError(t, call(t, api, owner, http.MethodPatch, breachPath(tenant, laptop.Id), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		_ = field
	}

	// Closing waits for a decision, and with a real risk for the reports.
	e := requireError(t, call(t, api, owner, http.MethodPost, breachPath(tenant, laptop.Id)+"/close", nil), http.StatusConflict, apierror.BreachIncomplete)
	if e.Details == nil || len(*e.Details) != 1 || (*e.Details)[0].Field == nil || *(*e.Details)[0].Field != "real_risk" {
		t.Errorf("incomplete = %+v", e.Details)
	}
	b = changeBreach(t, api, owner, tenant, laptop.Id, map[string]any{
		"encrypted": "no", "recovered": "no", "malicious": "unknown", "sensitivity": "high", "misuse_likelihood": "medium",
		"real_risk": true, "assessment_notes": "Health notes were in the file.",
	})
	if b.RealRisk == nil || !*b.RealRisk || b.AssessedBy == nil || b.AssessedBy.Id != owner.id || b.AssessedAt == nil {
		t.Errorf("assessed = %+v", b)
	}
	e = requireError(t, call(t, api, owner, http.MethodPost, breachPath(tenant, laptop.Id)+"/close", nil), http.StatusConflict, apierror.BreachIncomplete)
	var missing []string
	for _, d := range *e.Details {
		if d.Field != nil {
			missing = append(missing, *d.Field)
		}
	}
	if !slices.Equal(missing, []string{"commissioner", "people_notified_on"}) {
		t.Errorf("missing = %v", missing)
	}
	changeBreach(t, api, owner, tenant, laptop.Id, map[string]any{
		"steps_taken": "Changed every password the laptop held.", "commissioner": "federal",
		"commissioner_reported_on": "2026-12-12", "people_notified_on": "2026-12-12", "notified_how": []string{"email", "mail"},
		"contact_name": "Privacy Officer", "contact_email": "privacy@example.ca",
	})
	// Nothing changed is no change.
	changeBreach(t, api, owner, tenant, laptop.Id, map[string]any{"commissioner": "federal"})
	rec = call(t, api, owner, http.MethodPost, breachPath(tenant, laptop.Id)+"/close", nil)
	requireStatus(t, rec, http.StatusOK)
	if b = decode[oapi.Breach](t, rec); b.Status != oapi.BreachStatusClosed || b.ClosedBy == nil || b.ClosedBy.Id != owner.id || b.ClosedAt == nil {
		t.Errorf("closed = %+v", b)
	}

	// A closed breach changes only once reopened.
	requireError(t, call(t, api, owner, http.MethodPatch, breachPath(tenant, laptop.Id), map[string]any{"title": "x"}), http.StatusConflict, apierror.BreachClosed)
	requireError(t, call(t, api, owner, http.MethodPost, breachPath(tenant, laptop.Id)+"/close", nil), http.StatusConflict, apierror.BreachClosed)
	requireError(t, call(t, api, owner, http.MethodPost, breachPath(tenant, wrongList.Id)+"/reopen", nil), http.StatusConflict, apierror.Conflict)
	rec = call(t, api, owner, http.MethodPost, breachPath(tenant, laptop.Id)+"/reopen", nil)
	requireStatus(t, rec, http.StatusOK)
	if b = decode[oapi.Breach](t, rec); b.Status != oapi.BreachStatusOpen || b.ClosedAt != nil || b.ClosedBy != nil {
		t.Errorf("reopened = %+v", b)
	}

	// The history and the audit log name steps, never what was written.
	want := []string{"reported", "changed:affected", "assessed", "changed:assessment", "commissioner_reported", "people_notified",
		"changed:steps,notifying", "closed", "reopened"}
	if got := breachHistory(t, api, owner, tenant, laptop.Id); !slices.Equal(got, want) {
		t.Errorf("history = %v\nwant      %v", got, want)
	}
	var actions []string
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "breach.") {
			if strings.Contains(a, "laptop") || strings.Contains(a, "Health") {
				t.Errorf("the audit log holds what was written: %s", a)
			}
			actions = append(actions, strings.Fields(a)[0])
		}
	}
	if want := []string{"breach.reported", "breach.reported", "breach.assessed", "breach.commissioner_reported",
		"breach.people_notified", "breach.closed", "breach.reopened"}; !slices.Equal(actions, want) {
		t.Errorf("audit = %v", actions)
	}
}

func TestBreachesInAReadOnlyWorkspace(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	ended := time.Now().Add(-time.Minute)
	setBilling(t, api, owner, tenant, "trial", &ended)

	// The law's duty does not wait for billing.
	b := reportBreach(t, api, staff, tenant, map[string]any{"title": "Lost papers", "discovered_on": "2026-12-11"})
	changeBreach(t, api, owner, tenant, b.Id, map[string]any{"real_risk": false})
	requireStatus(t, call(t, api, owner, http.MethodPost, breachPath(tenant, b.Id)+"/close", nil), http.StatusOK)
	requireStatus(t, call(t, api, owner, http.MethodPost, breachPath(tenant, b.Id)+"/reopen", nil), http.StatusOK)
	// Other changes are still refused.
	requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant), map[string]any{"first_name": "Alex"}), http.StatusForbidden, apierror.WorkspaceReadOnly)
}
