package e2e

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func auditPath(tenantID uuid.UUID, query url.Values) string {
	p := "/v1/tenants/" + tenantID.String() + "/audit-events"
	if len(query) > 0 {
		p += "?" + query.Encode()
	}
	return p
}

func listAudit(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query url.Values) oapi.AuditEventPage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, auditPath(tenantID, query), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AuditEventPage](t, rec)
}

// TestAuditLog: owners read their workspace's audit log, newest first,
// filtered and a page at a time; no one else does (decision 0043).
func TestAuditLog(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Only owners.
	for _, p := range []person{admin, staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, auditPath(tenant, nil), nil), http.StatusForbidden, apierror.PermissionDenied)
	}

	// Something to read: the admin deletes a person.
	jo := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo"})
	requireStatus(t, call(t, api, admin, http.MethodDelete, personPath(tenant, jo.Id), nil), http.StatusNoContent)

	page := listAudit(t, api, owner, tenant, nil)
	if len(page.Data) == 0 {
		t.Fatal("the audit log is empty")
	}
	first := page.Data[0]
	if first.Action != "person.deleted" || first.EntityType != "person" || first.EntityId == nil || *first.EntityId != jo.Id ||
		first.Actor == nil || first.Actor.Id != admin.id || first.Actor.DisplayName == "" || first.Metadata == nil {
		t.Errorf("newest event = %+v", first)
	}
	for i := 1; i < len(page.Data); i++ {
		if page.Data[i].CreatedAt.After(page.Data[i-1].CreatedAt) {
			t.Errorf("events out of order at %d", i)
		}
	}

	// Filters.
	byAdmin := listAudit(t, api, owner, tenant, url.Values{"actor_id": {admin.id.String()}})
	for _, e := range byAdmin.Data {
		if e.Actor == nil || e.Actor.Id != admin.id {
			t.Errorf("actor filter let through %+v", e)
		}
	}
	aboutJo := listAudit(t, api, owner, tenant, url.Values{"entity_type": {"person"}, "entity_id": {jo.Id.String()}})
	if len(aboutJo.Data) != 1 || aboutJo.Data[0].Action != "person.deleted" {
		t.Errorf("events about Jo = %+v", aboutJo.Data)
	}
	if got := listAudit(t, api, owner, tenant, url.Values{"entity_type": {"mailing"}}); len(got.Data) != 0 {
		t.Errorf("no mailings yet, got %+v", got.Data)
	}

	// A page at a time, each event once.
	all := listAudit(t, api, owner, tenant, url.Values{"limit": {"100"}}).Data
	seen := map[uuid.UUID]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		q := url.Values{"limit": {"1"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		p := listAudit(t, api, owner, tenant, q)
		for _, e := range p.Data {
			if seen[e.Id] {
				t.Fatalf("event %s seen twice", e.Id)
			}
			seen[e.Id] = true
		}
		if p.Page.NextCursor == nil || pages > len(all) {
			break
		}
		cursor = *p.Page.NextCursor
	}
	if len(seen) != len(all) {
		t.Errorf("paged through %d events, want %d", len(seen), len(all))
	}

	// Bad requests.
	for _, q := range []url.Values{{"limit": {"0"}}, {"limit": {"101"}}, {"entity_type": {"Person;"}}} {
		requireError(t, call(t, api, owner, http.MethodGet, auditPath(tenant, q), nil), http.StatusBadRequest, apierror.BadRequest)
	}
	requireError(t, call(t, api, owner, http.MethodGet, auditPath(tenant, url.Values{"cursor": {"not a cursor"}}), nil),
		http.StatusBadRequest, apierror.InvalidCursor)

	// Another workspace's owner sees none of it, through either workspace.
	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	requireError(t, call(t, api, outsider, http.MethodGet, auditPath(tenant, nil), nil), http.StatusNotFound, apierror.NotFound)
	for _, e := range listAudit(t, api, outsider, other.Id, url.Values{"limit": {"100"}}).Data {
		if e.EntityId != nil && *e.EntityId == jo.Id {
			t.Errorf("another workspace sees %+v", e)
		}
	}
	// A cursor from this workspace finds nothing there.
	if got := listAudit(t, api, outsider, other.Id, url.Values{"cursor": {cursor}}); len(got.Data) != 0 {
		t.Errorf("a foreign cursor returned %+v", got.Data)
	}
}
