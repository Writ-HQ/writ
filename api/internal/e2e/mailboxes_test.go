package e2e

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func testMailboxSealer(t *testing.T) *mailboxes.Sealer {
	t.Helper()
	s, err := mailboxes.NewSealer(bytes.Repeat([]byte{7}, mailboxes.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mailboxPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/mailbox"
}

// TestOwnMailboxOverHTTP: who may see, connect and disconnect their own
// mailbox, how a failed test is answered, and that leaving the workspace
// disconnects it (decision 0086). The SMTP side is tested in package
// mailboxes against a stand-in server.
func TestOwnMailboxOverHTTP(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	tenant := tm.tenant.Id
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]

	requireError(t, call(t, api, volunteer, http.MethodGet, mailboxPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodDelete, mailboxPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)

	rec := call(t, api, staff, http.MethodGet, mailboxPath(tenant), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if got := decode[oapi.OwnMailboxState](t, rec); !got.Available || got.Mailbox != nil {
		t.Errorf("before connecting: %+v", got)
	}

	body := map[string]any{
		"address": "sam@example.test", "display_name": "Sam", "host": "smtp.example.test", "port": 25,
		"username": "sam@example.test", "password": "app-password",
	}
	requireError(t, call(t, api, staff, http.MethodPut, mailboxPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	body["port"] = 587
	body["host"] = "not a host"
	requireError(t, call(t, api, staff, http.MethodPut, mailboxPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	// Nothing listens on 127.0.0.1:587 here: the test fails at connecting,
	// and nothing is saved.
	body["host"] = "127.0.0.1"
	requireError(t, call(t, api, staff, http.MethodPut, mailboxPath(tenant), body), http.StatusUnprocessableEntity, apierror.ConnectionFailed)
	if got := decode[oapi.OwnMailboxState](t, call(t, api, staff, http.MethodGet, mailboxPath(tenant), nil)); got.Mailbox != nil {
		t.Errorf("a failed test saved a mailbox: %+v", got.Mailbox)
	}

	// A connected mailbox (seeded, since no real server is reachable) is
	// shown to its owner only, without its password.
	seeded := seedOwnMailbox(t, tenant, staff.id)
	got := decode[oapi.OwnMailboxState](t, call(t, api, staff, http.MethodGet, mailboxPath(tenant), nil))
	if got.Mailbox == nil || got.Mailbox.Id != seeded || got.Mailbox.Status != oapi.Working || got.Mailbox.Port != 587 {
		t.Errorf("the staff member's mailbox: %+v", got.Mailbox)
	}
	if bytes.Contains(call(t, api, staff, http.MethodGet, mailboxPath(tenant), nil).Body.Bytes(), []byte("password")) {
		t.Error("the response mentions a password")
	}
	if got := decode[oapi.OwnMailboxState](t, call(t, api, owner, http.MethodGet, mailboxPath(tenant), nil)); got.Mailbox != nil {
		t.Errorf("the owner sees the staff member's mailbox: %+v", got.Mailbox)
	}

	// Disconnecting works in a read-only workspace; connecting does not.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() - interval '1 hour' WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	requireError(t, call(t, api, staff, http.MethodPut, mailboxPath(tenant), body), http.StatusForbidden, apierror.WorkspaceReadOnly)
	if rec := call(t, api, staff, http.MethodDelete, mailboxPath(tenant), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}
	if got := decode[oapi.OwnMailboxState](t, call(t, api, staff, http.MethodGet, mailboxPath(tenant), nil)); got.Mailbox != nil {
		t.Errorf("after disconnecting: %+v", got.Mailbox)
	}
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET billing_status = 'comped', trial_ends_at = NULL WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}

	// Removing a member disconnects their mailbox.
	again := seedOwnMailbox(t, tenant, staff.id)
	members := decode[oapi.MemberList](t, call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/members", nil))
	var memberID uuid.UUID
	for _, m := range members.Data {
		if m.UserId == staff.id {
			memberID = m.Id
		}
	}
	if rec := call(t, api, owner, http.MethodDelete, "/v1/tenants/"+tenant.String()+"/members/"+memberID.String(), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("removing the member = %d %s", rec.Code, rec.Body)
	}
	var live int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM mailboxes WHERE id = $1 AND deleted_at IS NULL", again).Scan(&live); err != nil || live != 0 {
		t.Errorf("a removed member's mailbox is still connected: %d (%v)", live, err)
	}
}

// seedOwnMailbox connects a mailbox for a member as the superuser.
func seedOwnMailbox(t *testing.T, tenantID, userID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO mailboxes (tenant_id, user_id, address, display_name, host, port, username, password_sealed, verified_at) "+
			"VALUES ($1, $2, 'sam@example.test', 'Sam', 'smtp.example.test', 587, 'sam@example.test', '\\x01', now()) RETURNING id",
		tenantID, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
