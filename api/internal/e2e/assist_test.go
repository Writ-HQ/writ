package e2e

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func assistantsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/assistants"
}

func suggestionsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/suggestions"
}

// seedSuggestion stands in for an assistant: none is built yet.
func seedSuggestion(t *testing.T, tenantID uuid.UUID, assistant string, lasts time.Duration) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		`INSERT INTO assist_suggestions (tenant_id, assistant, subject_type, subject_id, body, expires_at)
		 VALUES ($1, $2, 'case', gen_random_uuid(), '{"reply":"Thank you for writing."}', now() + $3::interval) RETURNING id`,
		tenantID, assistant, lasts.String()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func listSuggestionIDs(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []uuid.UUID {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, suggestionsPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	var out []uuid.UUID
	for _, s := range decode[oapi.SuggestionPage](t, rec).Data {
		out = append(out, s.Id)
	}
	return out
}

func TestAssistants(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Owners and admins see every switch, all off; the briefing is not
	// built yet.
	rec := call(t, api, admin, http.MethodGet, assistantsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	list := decode[oapi.AssistantList](t, rec).Data
	if len(list) != 3 || list[0].Assistant != oapi.ComplianceCheck || !list[0].Available || list[0].Enabled || list[0].UpdatedAt != nil || !list[1].Available || list[2].Available {
		t.Errorf("assistants = %+v", list)
	}
	for _, p := range []person{staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, assistantsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodPut, assistantsPath(tenant)+"/intake", map[string]any{"enabled": false}), http.StatusForbidden, apierror.PermissionDenied)
	}

	// One not built cannot be turned on; turning off is always allowed,
	// and recorded.
	requireError(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/briefing", map[string]any{"enabled": true}), http.StatusConflict, apierror.AssistantUnavailable)
	rec = call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/briefing", map[string]any{"enabled": false})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Assistant](t, rec); got.Enabled || got.UpdatedAt == nil {
		t.Errorf("after turning off: %+v", got)
	}
	requireError(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/nonsense", map[string]any{"enabled": false}), http.StatusNotFound, apierror.NotFound)
	if got := strings.Join(auditActions(t, tenant, owner), "\n"); !strings.Contains(got, `assistant.turned_off by `+owner.id.String()+` {"assistant": "briefing"}`) {
		t.Errorf("audit log:\n%s", got)
	}

	// Suggestions are seen by the roles that see what they work on.
	intake := seedSuggestion(t, tenant, "intake", 24*time.Hour)
	briefing := seedSuggestion(t, tenant, "briefing", 24*time.Hour)
	ranOut := seedSuggestion(t, tenant, "intake", -time.Hour)
	if got := listSuggestionIDs(t, api, owner, tenant, ""); len(got) != 3 || got[0] != ranOut {
		t.Errorf("owner's suggestions = %v", got)
	}
	if got := listSuggestionIDs(t, api, staff, tenant, ""); len(got) != 2 {
		t.Errorf("staff see %v, want the two intake suggestions", got)
	}
	if got := listSuggestionIDs(t, api, owner, tenant, "?pending=true"); len(got) != 2 {
		t.Errorf("pending = %v, want the two that have not run out", got)
	}
	if got := listSuggestionIDs(t, api, owner, tenant, "?assistant=briefing"); len(got) != 1 || got[0] != briefing {
		t.Errorf("briefing = %v", got)
	}
	if got := listSuggestionIDs(t, api, owner, tenant, "?limit=1"); len(got) != 1 {
		t.Errorf("a page of one = %v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, suggestionsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, owner, http.MethodGet, suggestionsPath(tenant)+"?cursor=nonsense", nil), http.StatusBadRequest, apierror.InvalidCursor)
	requireStatus(t, call(t, api, owner, http.MethodGet, suggestionsPath(tenant)+"?subject_type=case", nil), http.StatusBadRequest)

	// Dismissing: once, by a role that may act, never one run out.
	dismiss := func(as person, tenantID, id uuid.UUID) *httptest.ResponseRecorder {
		return call(t, api, as, http.MethodPost, suggestionsPath(tenantID)+"/"+id.String()+"/dismiss", nil)
	}
	requireError(t, dismiss(staff, tenant, briefing), http.StatusNotFound, apierror.NotFound)
	rec = dismiss(staff, tenant, intake)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Suggestion](t, rec); got.Status != oapi.SuggestionStatusDismissed || got.DecidedBy == nil || *got.DecidedBy != staff.id {
		t.Errorf("dismissed = %+v", got)
	}
	requireError(t, dismiss(staff, tenant, intake), http.StatusConflict, apierror.Conflict)
	requireError(t, dismiss(owner, tenant, ranOut), http.StatusConflict, apierror.Conflict)
	if got := strings.Join(auditActions(t, tenant, owner), "\n"); !strings.Contains(got, "suggestion.dismissed by "+staff.id.String()) || strings.Contains(got, "Thank you") {
		t.Errorf("the dismissal is not in the audit log, or the log holds the suggestion:\n%s", got)
	}

	// Another workspace sees none of it.
	other := newTeam(t, api)
	if got := listSuggestionIDs(t, api, other.people["owner"], other.tenant.Id, ""); len(got) != 0 {
		t.Errorf("another workspace's suggestions = %v", got)
	}
	requireError(t, dismiss(other.people["owner"], other.tenant.Id, briefing), http.StatusNotFound, apierror.NotFound)
	requireError(t, dismiss(other.people["owner"], tenant, briefing), http.StatusNotFound, apierror.NotFound)
}
