package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/audit/auditdb"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// newNamedPerson signs in a new user whose identity provider profile has
// a name and a verified email address, all fictional.
func newNamedPerson(t *testing.T, api *testAPI, name, email string) person {
	t.Helper()
	subject := newSubject()
	api.idp.SetProfile(subject, authtest.Profile{Name: name, Email: email, EmailVerified: true})
	token := api.idp.Sign(t, authtest.Token{Subject: subject})
	return person{id: me(t, api, token).Id, token: token}
}

// team is an office with one active member in each role. The owner, a
// platform admin, created it; the others joined in the order admin,
// staff, volunteer.
type team struct {
	tenant oapi.Tenant
	people map[string]person    // by role
	ids    map[string]uuid.UUID // membership id, by role
}

func newTeam(t *testing.T, api *testAPI) team {
	t.Helper()
	return newTeamOfKind(t, api, "Example Office", oapi.TenantKindOffice)
}

// newTeamOfKind is newTeam for a tenant of another kind.
func newTeamOfKind(t *testing.T, api *testAPI, name string, kind oapi.TenantKind) team {
	t.Helper()
	owner := newPlatformAdmin(t, api)
	tm := team{
		tenant: createTenantOfKind(t, api, owner, name, kind),
		people: map[string]person{"owner": owner},
		ids:    map[string]uuid.UUID{},
	}
	for _, role := range []string{"admin", "staff", "volunteer"} {
		p := newNamedPerson(t, api, "Example "+role, role+"@example.test")
		tm.people[role] = p
		tm.ids[role] = addMember(t, tm.tenant.Id, owner, p, role, "active")
	}
	for _, m := range listMembers(t, api, tm.tenant.Id, owner, "").Data {
		if m.UserId == owner.id {
			tm.ids["owner"] = m.Id
		}
	}
	if tm.ids["owner"] == uuid.Nil {
		t.Fatal("the creator is not on the team list")
	}
	return tm
}

func membersPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/members"
}

func memberPath(tenantID, memberID uuid.UUID) string {
	return membersPath(tenantID) + "/" + memberID.String()
}

func listMembers(t *testing.T, api http.Handler, tenantID uuid.UUID, as person, query string) oapi.MemberList {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, membersPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.MemberList](t, rec)
}

// roles returns each active member's role by membership id, as the owner
// sees the team. The owner must still be on it.
func roles(t *testing.T, api http.Handler, tm team, as person) map[uuid.UUID]string {
	t.Helper()
	out := map[uuid.UUID]string{}
	for _, m := range listMembers(t, api, tm.tenant.Id, as, "").Data {
		out[m.Id] = string(m.Role)
	}
	return out
}

// memberEvent is one audit event about a membership.
type memberEvent struct {
	action   string
	actor    uuid.UUID
	entity   uuid.UUID
	metadata map[string]any
}

// memberEvents returns the tenant's audit events about memberships,
// oldest first.
func memberEvents(t *testing.T, tenantID uuid.UUID, p person) []memberEvent {
	t.Helper()
	return eventsAbout(t, tenantID, p, "membership")
}

// eventsAbout returns the tenant's audit events about one type of entity,
// oldest first.
func eventsAbout(t *testing.T, tenantID uuid.UUID, p person, entityType string) []memberEvent {
	t.Helper()
	var out []memberEvent
	err := database.WithTenant(t.Context(), db.App, tenantID, p.id, func(tx pgx.Tx) error {
		events, err := auditdb.New(tx).ListAuditEvents(t.Context(), 200)
		for _, e := range events {
			if e.EntityType != entityType {
				continue
			}
			ev := memberEvent{action: e.Action, actor: e.ActorUserID.UUID, entity: e.EntityID.UUID}
			if err := json.Unmarshal(e.Metadata, &ev.metadata); err != nil {
				t.Fatalf("metadata %s: %v", e.Metadata, err)
			}
			out = append(out, ev)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(out)
	return out
}

func TestTeamList(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	order := []string{"owner", "admin", "staff", "volunteer"}

	t.Run("owners, admins and staff see the whole team in the order it joined", func(t *testing.T) {
		for _, role := range []string{"owner", "admin", "staff"} {
			list := listMembers(t, api, tm.tenant.Id, tm.people[role], "")
			var got []string
			for _, m := range list.Data {
				got = append(got, string(m.Role))
			}
			if !slices.Equal(got, order) || list.Page.NextCursor != nil {
				t.Errorf("%s sees %v (next %v), want %v and no next page", role, got, list.Page.NextCursor, order)
			}
		}
	})

	t.Run("each member comes with their ids, name and verified address", func(t *testing.T) {
		for _, m := range listMembers(t, api, tm.tenant.Id, tm.people["admin"], "").Data {
			role := string(m.Role)
			if m.Id != tm.ids[role] || m.UserId != tm.people[role].id {
				t.Errorf("the %s has id %s and user %s, want %s and %s", role, m.Id, m.UserId, tm.ids[role], tm.people[role].id)
			}
			if m.CreatedAt.IsZero() || m.UpdatedAt.IsZero() {
				t.Errorf("the %s has no timestamps", role)
			}
			if role == "owner" {
				// Signed in with nothing in their profile yet.
				if m.DisplayName != "" || m.Email != nil {
					t.Errorf("the owner shows as %q, %v; want no name and no address", m.DisplayName, m.Email)
				}
				continue
			}
			if m.DisplayName != "Example "+role || m.Email == nil || *m.Email != role+"@example.test" {
				t.Errorf("the %s shows as %q, %v", role, m.DisplayName, m.Email)
			}
		}
	})

	t.Run("volunteers may not see the team", func(t *testing.T) {
		requireError(t, call(t, api, tm.people["volunteer"], http.MethodGet, membersPath(tm.tenant.Id), nil),
			http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("anyone outside the tenant gets 404", func(t *testing.T) {
		requireError(t, call(t, api, newPerson(t, api), http.MethodGet, membersPath(tm.tenant.Id), nil),
			http.StatusNotFound, apierror.NotFound)
	})

	t.Run("pages", func(t *testing.T) {
		owner := tm.people["owner"]
		first := listMembers(t, api, tm.tenant.Id, owner, "?limit=3")
		if len(first.Data) != 3 || first.Page.NextCursor == nil {
			t.Fatalf("first page: %d members, next %v; want 3 and a cursor", len(first.Data), first.Page.NextCursor)
		}
		second := listMembers(t, api, tm.tenant.Id, owner, "?limit=3&cursor="+url.QueryEscape(*first.Page.NextCursor))
		if len(second.Data) != 1 || second.Data[0].Id != tm.ids["volunteer"] || second.Page.NextCursor != nil {
			t.Errorf("second page: %+v, want only the volunteer and no next page", second)
		}

		requireError(t, call(t, api, owner, http.MethodGet, membersPath(tm.tenant.Id)+"?limit=0", nil),
			http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, owner, http.MethodGet, membersPath(tm.tenant.Id)+"?limit=101", nil),
			http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, owner, http.MethodGet, membersPath(tm.tenant.Id)+"?cursor=not-a-cursor", nil),
			http.StatusBadRequest, apierror.InvalidCursor)
	})

	t.Run("suspended and removed members are not on it", func(t *testing.T) {
		tm := newTeam(t, api)
		owner := tm.people["owner"]
		addMember(t, tm.tenant.Id, owner, newPerson(t, api), "staff", "suspended")
		removed := addMember(t, tm.tenant.Id, owner, newPerson(t, api), "staff", "active")
		inTenantAs(t, tm.tenant.Id, owner, "UPDATE memberships SET deleted_at = now() WHERE id = $1", removed)
		if n := len(listMembers(t, api, tm.tenant.Id, owner, "").Data); n != 4 {
			t.Errorf("listed %d members, want the 4 active ones", n)
		}
	})

	// The owner is also in another tenant. memberships_own_select shows a
	// user all of their own memberships, so the list must filter by the
	// tenant itself.
	t.Run("it is this tenant's team only", func(t *testing.T) {
		tm := newTeam(t, api)
		owner := tm.people["owner"]
		other := createTenant(t, api, owner, "Another Campaign")
		outsider := newPerson(t, api)
		addMember(t, other.Id, owner, outsider, "staff", "active")

		list := listMembers(t, api, tm.tenant.Id, owner, "").Data
		if len(list) != 4 {
			t.Errorf("listed %d members, want 4", len(list))
		}
		for _, m := range list {
			if m.Id != tm.ids[string(m.Role)] {
				t.Errorf("listed %+v, which is not on this team", m)
			}
		}
	})
}

func TestChangeMemberRole(t *testing.T) {
	api := newAPI(t, auth.Options{})

	tests := []struct {
		name          string
		actor, target string
		role          string
		status        int
	}{
		{"an owner makes staff an admin", "owner", "staff", "admin", http.StatusOK},
		{"an owner makes a volunteer an owner", "owner", "volunteer", "owner", http.StatusOK},
		{"an admin makes staff a volunteer", "admin", "staff", "volunteer", http.StatusOK},
		{"an admin makes a volunteer an admin", "admin", "volunteer", "admin", http.StatusOK},
		{"an admin steps down to staff", "admin", "admin", "staff", http.StatusOK},
		{"an admin may not make anyone an owner", "admin", "staff", "owner", http.StatusForbidden},
		{"an admin may not make themselves an owner", "admin", "admin", "owner", http.StatusForbidden},
		{"an admin may not change an owner", "admin", "owner", "staff", http.StatusForbidden},
		{"staff may not change roles", "staff", "volunteer", "admin", http.StatusForbidden},
		{"a volunteer may not change their own role", "volunteer", "volunteer", "admin", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tm := newTeam(t, api)
			actor, target := tm.people[tt.actor], tm.ids[tt.target]
			rec := call(t, api, actor, http.MethodPatch, memberPath(tm.tenant.Id, target), map[string]any{"role": tt.role})

			if tt.status != http.StatusOK {
				requireError(t, rec, tt.status, apierror.PermissionDenied)
				if got := roles(t, api, tm, tm.people["owner"])[target]; got != tt.target {
					t.Errorf("the %s is now %q", tt.target, got)
				}
				if events := memberEvents(t, tm.tenant.Id, actor); len(events) != 0 {
					t.Errorf("a refused change was audited: %+v", events)
				}
				return
			}

			requireStatus(t, rec, http.StatusOK)
			got := decode[oapi.Member](t, rec)
			if got.Id != target || got.UserId != tm.people[tt.target].id || string(got.Role) != tt.role {
				t.Errorf("response = %+v, want the %s with role %s", got, tt.target, tt.role)
			}
			if r := roles(t, api, tm, tm.people["owner"])[target]; r != tt.role {
				t.Errorf("the team list says %q, want %s", r, tt.role)
			}
			// The member's own next request carries the new role.
			tenant := decode[oapi.Tenant](t, call(t, api, tm.people[tt.target], http.MethodGet, "/v1/tenants/"+tm.tenant.Id.String(), nil))
			if string(tenant.Role) != tt.role {
				t.Errorf("the member's own role is %q, want %s", tenant.Role, tt.role)
			}

			events := memberEvents(t, tm.tenant.Id, actor)
			if len(events) != 1 {
				t.Fatalf("audit = %+v, want one event", events)
			}
			e := events[0]
			want := map[string]any{"user_id": tm.people[tt.target].id.String(), "from": tt.target, "to": tt.role}
			if e.action != "member.role_changed" || e.actor != actor.id || e.entity != target || !sameMetadata(e.metadata, want) {
				t.Errorf("audit event = %+v, want member.role_changed by the %s on the %s with %v", e, tt.actor, tt.target, want)
			}
		})
	}

	tm := newTeam(t, api)
	owner := tm.people["owner"]
	staffPath := memberPath(tm.tenant.Id, tm.ids["staff"])

	t.Run("the role must be one of the four", func(t *testing.T) {
		for name, body := range map[string]any{
			"no role":         map[string]any{},
			"an empty role":   map[string]any{"role": ""},
			"an unknown role": map[string]any{"role": "superuser"},
		} {
			rec := call(t, api, owner, http.MethodPatch, staffPath, body)
			e := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
			if e.Details == nil || len(*e.Details) != 1 || *(*e.Details)[0].Field != "role" {
				t.Errorf("%s: details = %s, want one about role", name, rec.Body.String())
			}
		}
	})

	t.Run("permission comes before validation", func(t *testing.T) {
		requireError(t, call(t, api, tm.people["staff"], http.MethodPatch, staffPath, map[string]any{"role": "superuser"}),
			http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("the role a member already has changes nothing", func(t *testing.T) {
		rec := call(t, api, owner, http.MethodPatch, staffPath, map[string]any{"role": "staff"})
		requireStatus(t, rec, http.StatusOK)
		if got := decode[oapi.Member](t, rec); got.Role != oapi.RoleStaff {
			t.Errorf("role = %q, want staff", got.Role)
		}
		if events := memberEvents(t, tm.tenant.Id, owner); len(events) != 0 {
			t.Errorf("an unchanged role was audited: %+v", events)
		}
	})

	t.Run("a member who is not on this team is 404", func(t *testing.T) {
		other := newTeam(t, api)
		suspended := addMember(t, tm.tenant.Id, owner, newPerson(t, api), "staff", "suspended")
		removed := addMember(t, tm.tenant.Id, owner, newPerson(t, api), "staff", "active")
		inTenantAs(t, tm.tenant.Id, owner, "UPDATE memberships SET deleted_at = now() WHERE id = $1", removed)
		for name, id := range map[string]uuid.UUID{
			"an unknown id":           uuid.New(),
			"another tenant's member": other.ids["staff"],
			"a suspended member":      suspended,
			"a removed member":        removed,
		} {
			rec := call(t, api, owner, http.MethodPatch, memberPath(tm.tenant.Id, id), map[string]any{"role": "admin"})
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: status %d (%s), want 404", name, rec.Code, rec.Body.String())
			}
		}
		if got := roles(t, api, other, other.people["owner"])[other.ids["staff"]]; got != "staff" {
			t.Errorf("the other tenant's staff member is now %q", got)
		}
	})

	t.Run("a member id that is not a UUID is a bad request", func(t *testing.T) {
		requireError(t, call(t, api, owner, http.MethodPatch, membersPath(tm.tenant.Id)+"/not-a-uuid", map[string]any{"role": "admin"}),
			http.StatusBadRequest, apierror.BadRequest)
	})
}

func TestTheLastOwnerStays(t *testing.T) {
	api := newAPI(t, auth.Options{})

	t.Run("the only owner can neither step down nor leave", func(t *testing.T) {
		tm := newTeam(t, api)
		owner := tm.people["owner"]
		path := memberPath(tm.tenant.Id, tm.ids["owner"])
		requireError(t, call(t, api, owner, http.MethodPatch, path, map[string]any{"role": "admin"}), http.StatusConflict, apierror.LastOwner)
		requireError(t, call(t, api, owner, http.MethodDelete, path, nil), http.StatusConflict, apierror.LastOwner)
		if got := roles(t, api, tm, owner)[tm.ids["owner"]]; got != "owner" {
			t.Errorf("the owner is now %q", got)
		}
		if events := memberEvents(t, tm.tenant.Id, owner); len(events) != 0 {
			t.Errorf("a refused change was audited: %+v", events)
		}
	})

	t.Run("with a second owner either may step down, but not both", func(t *testing.T) {
		tm := newTeam(t, api)
		first, second := tm.people["owner"], tm.people["admin"]
		requireStatus(t, call(t, api, first, http.MethodPatch, memberPath(tm.tenant.Id, tm.ids["admin"]), map[string]any{"role": "owner"}), http.StatusOK)
		requireStatus(t, call(t, api, first, http.MethodPatch, memberPath(tm.tenant.Id, tm.ids["owner"]), map[string]any{"role": "staff"}), http.StatusOK)
		requireError(t, call(t, api, second, http.MethodDelete, memberPath(tm.tenant.Id, tm.ids["admin"]), nil), http.StatusConflict, apierror.LastOwner)
	})

	// memberships_own_select shows the owner their memberships in every
	// tenant; the count must be of this tenant's owners only.
	t.Run("owning another tenant does not count", func(t *testing.T) {
		tm := newTeam(t, api)
		owner := tm.people["owner"]
		createTenant(t, api, owner, "Another Campaign")
		requireError(t, call(t, api, owner, http.MethodDelete, memberPath(tm.tenant.Id, tm.ids["owner"]), nil), http.StatusConflict, apierror.LastOwner)
	})

	// Each demotion on its own is allowed; together they would leave no
	// owner. The tenant's lock makes them run one after the other, and the
	// second is refused: 409 if it still counts as an owner's request, or
	// 403 if its sender was demoted before it got the lock.
	t.Run("two owners demoting each other at once leave one owner", func(t *testing.T) {
		for range 5 {
			tm := newTeam(t, api)
			a, b := tm.people["owner"], tm.people["admin"]
			requireStatus(t, call(t, api, a, http.MethodPatch, memberPath(tm.tenant.Id, tm.ids["admin"]), map[string]any{"role": "owner"}), http.StatusOK)

			requests := []struct {
				actor  person
				target uuid.UUID
			}{{a, tm.ids["admin"]}, {b, tm.ids["owner"]}}
			codes := make([]int, len(requests))
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i, r := range requests {
				wg.Go(func() {
					<-start
					codes[i] = call(t, api, r.actor, http.MethodPatch, memberPath(tm.tenant.Id, r.target), map[string]any{"role": "staff"}).Code
				})
			}
			close(start)
			wg.Wait()

			slices.Sort(codes)
			if codes[0] != http.StatusOK || (codes[1] != http.StatusForbidden && codes[1] != http.StatusConflict) {
				t.Errorf("statuses = %v, want one 200 and one 403 or 409", codes)
			}
			owners := 0
			for _, role := range roles(t, api, tm, tm.people["staff"]) {
				if role == "owner" {
					owners++
				}
			}
			if owners != 1 {
				t.Errorf("%d owners left, want 1", owners)
			}
		}
	})
}

func TestRemoveMember(t *testing.T) {
	api := newAPI(t, auth.Options{})

	tests := []struct {
		name          string
		actor, target string
		status        int
	}{
		{"an owner removes an admin", "owner", "admin", http.StatusNoContent},
		{"an admin removes staff", "admin", "staff", http.StatusNoContent},
		{"an admin removes a volunteer", "admin", "volunteer", http.StatusNoContent},
		{"an admin may leave", "admin", "admin", http.StatusNoContent},
		{"staff may leave", "staff", "staff", http.StatusNoContent},
		{"a volunteer may leave", "volunteer", "volunteer", http.StatusNoContent},
		{"an admin may not remove an owner", "admin", "owner", http.StatusForbidden},
		{"staff may not remove anyone else", "staff", "volunteer", http.StatusForbidden},
		{"a volunteer may not remove anyone else", "volunteer", "staff", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tm := newTeam(t, api)
			owner, actor, target := tm.people["owner"], tm.people[tt.actor], tm.ids[tt.target]
			rec := call(t, api, actor, http.MethodDelete, memberPath(tm.tenant.Id, target), nil)

			if tt.status != http.StatusNoContent {
				requireError(t, rec, tt.status, apierror.PermissionDenied)
				if _, ok := roles(t, api, tm, owner)[target]; !ok {
					t.Errorf("the %s was removed", tt.target)
				}
				return
			}

			requireStatus(t, rec, http.StatusNoContent)
			if rec.Body.Len() != 0 {
				t.Errorf("body = %q, want none", rec.Body.String())
			}
			if _, ok := roles(t, api, tm, owner)[target]; ok {
				t.Errorf("the %s is still on the team", tt.target)
			}
			// Their very next request to the tenant is 404, and it is gone
			// from their list of tenants.
			gone := tm.people[tt.target]
			requireError(t, call(t, api, gone, http.MethodGet, "/v1/tenants/"+tm.tenant.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
			if list := decode[oapi.TenantList](t, call(t, api, gone, http.MethodGet, "/v1/tenants", nil)); len(list.Data) != 0 {
				t.Errorf("the removed member still lists %d tenants", len(list.Data))
			}
			requireError(t, call(t, api, owner, http.MethodDelete, memberPath(tm.tenant.Id, target), nil), http.StatusNotFound, apierror.NotFound)

			events := memberEvents(t, tm.tenant.Id, owner)
			if len(events) != 1 {
				t.Fatalf("audit = %+v, want one event", events)
			}
			e := events[0]
			want := map[string]any{"user_id": gone.id.String(), "role": tt.target, "left": tt.actor == tt.target}
			if e.action != "member.removed" || e.actor != actor.id || e.entity != target || !sameMetadata(e.metadata, want) {
				t.Errorf("audit event = %+v, want member.removed by the %s on the %s with %v", e, tt.actor, tt.target, want)
			}
		})
	}

	t.Run("a member who is not on this team is 404", func(t *testing.T) {
		tm, other := newTeam(t, api), newTeam(t, api)
		for name, id := range map[string]uuid.UUID{
			"an unknown id":           uuid.New(),
			"another tenant's member": other.ids["staff"],
		} {
			rec := call(t, api, tm.people["owner"], http.MethodDelete, memberPath(tm.tenant.Id, id), nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: status %d (%s), want 404", name, rec.Code, rec.Body.String())
			}
		}
		if _, ok := roles(t, api, other, other.people["owner"])[other.ids["staff"]]; !ok {
			t.Error("the other tenant's staff member was removed")
		}
	})

	// How a platform admin hands an office over: make someone else an
	// owner, then leave (docs/before-launch.md).
	t.Run("the creator hands over and leaves", func(t *testing.T) {
		tm := newTeam(t, api)
		creator, successor := tm.people["owner"], tm.people["admin"]
		requireStatus(t, call(t, api, creator, http.MethodPatch, memberPath(tm.tenant.Id, tm.ids["admin"]), map[string]any{"role": "owner"}), http.StatusOK)
		requireStatus(t, call(t, api, creator, http.MethodDelete, memberPath(tm.tenant.Id, tm.ids["owner"]), nil), http.StatusNoContent)

		requireError(t, call(t, api, creator, http.MethodGet, "/v1/tenants/"+tm.tenant.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
		got := roles(t, api, tm, successor)
		if len(got) != 3 || got[tm.ids["admin"]] != "owner" {
			t.Errorf("after the hand-over the team is %v, want 3 members with the successor as owner", got)
		}
	})
}

// sameMetadata compares decoded audit metadata with what a test expects.
func sameMetadata(got, want map[string]any) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}
