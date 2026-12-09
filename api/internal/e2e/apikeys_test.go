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

func apiKeysPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/api-keys"
}

// makeKey makes a key as someone and returns it with the person a call
// with it is made as.
func makeKey(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) (oapi.CreatedApiKey, person) {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, apiKeysPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	k := decode[oapi.CreatedApiKey](t, rec)
	return k, person{id: as.id, token: k.Token}
}

func listKeys(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) map[uuid.UUID]oapi.ApiKey {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, apiKeysPath(tenantID)+"?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	out := map[uuid.UUID]oapi.ApiKey{}
	for _, k := range decode[oapi.ApiKeyPage](t, rec).Data {
		out[k.Id] = k
	}
	return out
}

func TestAPIKeys(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id

	// Owners and admins manage keys; no one else.
	for _, p := range []person{staff, tm.people["volunteer"]} {
		requireError(t, call(t, api, p, http.MethodPost, apiKeysPath(tenant), map[string]any{"name": "x", "role": "staff"}), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodGet, apiKeysPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	}
	for field, body := range map[string]map[string]any{
		"name":       {"name": "  ", "role": "staff"},
		"expires_at": {"name": "x", "role": "staff", "expires_at": time.Now().Add(-time.Hour)},
	} {
		requireKeyField(t, call(t, api, admin, http.MethodPost, apiKeysPath(tenant), body), field)
	}
	if rec := call(t, api, admin, http.MethodPost, apiKeysPath(tenant), map[string]any{"name": "x", "role": "owner"}); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an owner key = %d", rec.Code)
	}
	requireKeyField(t, call(t, api, admin, http.MethodPost, apiKeysPath(tenant),
		map[string]any{"name": "x", "role": "staff", "expires_at": time.Now().AddDate(3, 0, 0)}), "expires_at")

	// The secret is shown once.
	sync, viaSync := makeKey(t, api, admin, tenant, map[string]any{"name": " Newsletter sync ", "role": "staff"})
	if !strings.HasPrefix(sync.Token, "writ_") || len(sync.Token) != 48 || !strings.HasPrefix(sync.Token, sync.Prefix) || len(sync.Prefix) != 11 ||
		sync.Name != "Newsletter sync" || sync.Role != oapi.ApiKeyRoleStaff || sync.Status != oapi.CreatedApiKeyStatusActive ||
		sync.CreatedBy == nil || sync.CreatedBy.Id != admin.id || sync.ExpiresAt != nil || sync.LastUsedAt != nil {
		t.Errorf("made = %+v", sync)
	}
	rec := call(t, api, owner, http.MethodGet, apiKeysPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), sync.Token) || strings.Contains(rec.Body.String(), "token") {
		t.Error("the list shows a key's secret")
	}

	// A key works as its maker, for the operations open to keys.
	alex := addPerson(t, api, viaSync, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	requireStatus(t, call(t, api, viaSync, http.MethodGet, personPath(tenant, alex.Id), nil), http.StatusOK)
	requireStatus(t, call(t, api, viaSync, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/v1/me"},
		{http.MethodGet, "/v1/tenants"},
		{http.MethodGet, apiKeysPath(tenant)},
		{http.MethodPost, apiKeysPath(tenant)},
		{http.MethodGet, membersPath(tenant)},
		{http.MethodPost, "/v1/tenants/" + tenant.String() + "/exports"},
		{http.MethodPatch, "/v1/tenants/" + tenant.String()},
		{http.MethodPost, personPath(tenant, alex.Id) + "/merge"},
	} {
		requireError(t, call(t, api, viaSync, c.method, c.path, map[string]any{}), http.StatusForbidden, apierror.PermissionDenied)
	}

	// Every change made with it is in the audit log with its id.
	rec = call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/audit-events?entity_type=person&limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	var deleted *oapi.AuditEvent
	for _, e := range decode[oapi.AuditEventPage](t, rec).Data {
		if e.Action == "person.deleted" {
			deleted = &e
		}
	}
	if deleted == nil || deleted.Actor == nil || deleted.Actor.Id != admin.id || deleted.Metadata["api_key_id"] != sync.Id.String() {
		t.Errorf("the deletion's audit event = %+v", deleted)
	}

	// Its use is counted.
	k := listKeys(t, api, owner, tenant)[sync.Id]
	if k.RequestsLast30Days < 11 || k.LastUsedAt == nil || k.Status != oapi.ApiKeyStatusActive {
		t.Errorf("after use = %+v", k)
	}

	// Its role caps its maker's: a volunteer key sees no people.
	_, viaVolunteerKey := makeKey(t, api, owner, tenant, map[string]any{"name": "Read lists", "role": "volunteer"})
	requireError(t, call(t, api, viaVolunteerKey, http.MethodGet, peoplePath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, viaVolunteerKey, http.MethodGet, "/v1/tenants/"+tenant.String()+"/lists", nil), http.StatusOK)

	// Another workspace, even one its maker is in, is an unknown path.
	other := createTenantOfKind(t, api, owner, "Example Group", oapi.TenantKindAdvocacy)
	requireError(t, call(t, api, viaVolunteerKey, http.MethodGet, "/v1/tenants/"+other.Id.String()+"/lists", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodDelete, apiKeysPath(other.Id)+"/"+sync.Id.String(), nil), http.StatusNotFound, apierror.NotFound)

	// Revoked, it stops at once; revoking again changes nothing.
	requireStatus(t, call(t, api, owner, http.MethodDelete, apiKeysPath(tenant)+"/"+sync.Id.String(), nil), http.StatusNoContent)
	requireError(t, call(t, api, viaSync, http.MethodGet, peoplePath(tenant), nil), http.StatusUnauthorized, apierror.Unauthenticated)
	requireStatus(t, call(t, api, admin, http.MethodDelete, apiKeysPath(tenant)+"/"+sync.Id.String(), nil), http.StatusNoContent)
	if k := listKeys(t, api, owner, tenant)[sync.Id]; k.Status != oapi.ApiKeyStatusRevoked || k.RevokedBy == nil || k.RevokedBy.Id != owner.id || k.RevokedAt == nil {
		t.Errorf("revoked = %+v", k)
	}
	requireError(t, call(t, api, owner, http.MethodDelete, apiKeysPath(tenant)+"/"+uuid.NewString(), nil), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/audit-events?entity_type=api_key&limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	created, revoked := 0, 0
	for _, e := range decode[oapi.AuditEventPage](t, rec).Data {
		switch e.Action {
		case "api_key.created":
			created++
		case "api_key.revoked":
			revoked++
		}
	}
	if created != 2 || revoked != 1 || strings.Contains(rec.Body.String(), "writ_") {
		t.Errorf("audit: %d made, %d revoked; or the log holds a key", created, revoked)
	}

	// Not keys at all.
	for _, token := range []string{"writ_", "writ_" + strings.Repeat("A", 43), "writ_" + strings.Repeat("*", 43), sync.Token + "x"} {
		requireError(t, call(t, api, person{token: token}, http.MethodGet, peoplePath(tenant), nil), http.StatusUnauthorized, apierror.Unauthenticated)
	}
}

func TestAPIKeyFollowsItsMaker(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin := tm.people["owner"], tm.people["admin"]
	tenant := tm.tenant.Id

	adminKey, viaAdminKey := makeKey(t, api, admin, tenant, map[string]any{"name": "Admin's tool", "role": "admin"})
	requireStatus(t, call(t, api, viaAdminKey, http.MethodPost, "/v1/tenants/"+tenant.String()+"/tags", map[string]any{"name": "Volunteers"}), http.StatusCreated)

	// Made a volunteer, the admin's admin key does only what a volunteer may.
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, tm.ids["admin"]), map[string]any{"role": "volunteer"}), http.StatusOK)
	requireError(t, call(t, api, viaAdminKey, http.MethodGet, peoplePath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)

	// Once they leave, the key works nowhere, and says why in the list.
	requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["admin"]), nil), http.StatusNoContent)
	requireError(t, call(t, api, viaAdminKey, http.MethodGet, peoplePath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	if k := listKeys(t, api, owner, tenant)[adminKey.Id]; k.Status != oapi.ApiKeyStatusInactive {
		t.Errorf("a key whose maker left = %+v", k)
	}

	// A disabled account's keys are refused as the account is.
	_, viaOwnerKey := makeKey(t, api, owner, tenant, map[string]any{"name": "Owner's tool", "role": "staff", "expires_at": time.Now().Add(time.Hour)})
	requireStatus(t, call(t, api, viaOwnerKey, http.MethodGet, peoplePath(tenant), nil), http.StatusOK)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE users SET disabled_at = now() WHERE id = $1", owner.id); err != nil {
		t.Fatal(err)
	}
	requireError(t, call(t, api, viaOwnerKey, http.MethodGet, peoplePath(tenant), nil), http.StatusUnauthorized, apierror.AccountDisabled)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE users SET disabled_at = NULL WHERE id = $1", owner.id); err != nil {
		t.Fatal(err)
	}

	// Past its expiry, it is refused.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE api_keys SET expires_at = now() - interval '1 second' WHERE name = 'Owner''s tool' AND tenant_id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	requireError(t, call(t, api, viaOwnerKey, http.MethodGet, peoplePath(tenant), nil), http.StatusUnauthorized, apierror.Unauthenticated)
}

func TestAPIKeyLimit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]
	tenant := tm.tenant.Id
	var last oapi.CreatedApiKey
	for i := range 25 {
		last, _ = makeKey(t, api, owner, tenant, map[string]any{"name": "Tool " + string(rune('A'+i)), "role": "volunteer"})
	}
	requireError(t, call(t, api, owner, http.MethodPost, apiKeysPath(tenant), map[string]any{"name": "One too many", "role": "volunteer"}),
		http.StatusConflict, apierror.TooManyAPIKeys)
	// A revoked key makes room.
	requireStatus(t, call(t, api, owner, http.MethodDelete, apiKeysPath(tenant)+"/"+last.Id.String(), nil), http.StatusNoContent)
	makeKey(t, api, owner, tenant, map[string]any{"name": "In its place", "role": "volunteer"})

	// Paging walks all 26, newest first.
	var seen []uuid.UUID
	q := "?limit=10"
	for range 5 {
		rec := call(t, api, owner, http.MethodGet, apiKeysPath(tenant)+q, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.ApiKeyPage](t, rec)
		for _, k := range page.Data {
			seen = append(seen, k.Id)
		}
		if page.Page.NextCursor == nil {
			break
		}
		q = "?limit=10&cursor=" + *page.Page.NextCursor
	}
	if len(seen) != 26 {
		t.Errorf("paged through %d keys, want 26", len(seen))
	}
	requireError(t, call(t, api, owner, http.MethodGet, apiKeysPath(tenant)+"?cursor=bm90LWEta2V5", nil), http.StatusBadRequest, apierror.InvalidCursor)
}

// requireKeyField checks a 422 names the one field.
func requireKeyField(t *testing.T, rec *httptest.ResponseRecorder, field string) {
	t.Helper()
	body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
		t.Errorf("details = %+v, want one on %s", body.Details, field)
	}
}
