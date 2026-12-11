package e2e

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func invitationsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/invitations"
}

func invitationPath(tenantID, invitationID uuid.UUID) string {
	return invitationsPath(tenantID) + "/" + invitationID.String()
}

// invite has p invite an address to the tenant, and requires 201.
// invited is a new invitation and its token ("" when it is emailed).
type invited struct {
	Invitation oapi.Invitation
	Token      string
}

func invite(t *testing.T, api http.Handler, p person, tenantID uuid.UUID, email, role string) invited {
	t.Helper()
	return inviteWith(t, api, p, tenantID, map[string]any{"email": email, "role": role})
}

func inviteWith(t *testing.T, api http.Handler, p person, tenantID uuid.UUID, body map[string]any) invited {
	t.Helper()
	rec := call(t, api, p, http.MethodPost, invitationsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	got := decode[oapi.NewInvitation](t, rec)
	out := invited{Invitation: got.Invitation}
	if got.Token != nil {
		out.Token = *got.Token
	}
	return out
}

func preview(t *testing.T, api http.Handler, p person, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, p, http.MethodPost, "/v1/invitations/preview", map[string]any{"token": token})
}

func accept(t *testing.T, api http.Handler, p person, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, p, http.MethodPost, "/v1/invitations/accept", map[string]any{"token": token})
}

func pendingInvitations(t *testing.T, api http.Handler, tenantID uuid.UUID, as person) []oapi.Invitation {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, invitationsPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.InvitationList](t, rec).Data
}

func TestInviteAndAccept(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]

	created := invite(t, api, owner, tm.tenant.Id, "  New.Person@Example.test ", "staff")
	inv := created.Invitation
	if created.Token == "" || inv.Email != "New.Person@Example.test" || inv.Role != oapi.RoleStaff || inv.InvitedBy != owner.id ||
		inv.Delivery != oapi.InvitationDeliveryLink || inv.EmailedAt != nil {
		t.Errorf("created %+v, want a token and the trimmed address, staff, from the owner, as a link", created)
	}
	if lasts := inv.ExpiresAt.Sub(inv.CreatedAt); lasts < 7*24*time.Hour-time.Minute || lasts > 7*24*time.Hour+time.Minute {
		t.Errorf("the invitation lasts %v, want 7 days", lasts)
	}

	// Listed, without its token: that is shown once.
	rec := call(t, api, owner, http.MethodGet, invitationsPath(tm.tenant.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), created.Token) {
		t.Error("the list shows the token")
	}
	if list := decode[oapi.InvitationList](t, rec).Data; len(list) != 1 || list[0] != inv {
		t.Errorf("listed %+v, want the one invitation", list)
	}

	// The invitee signs in with the address, verified, in another case.
	newcomer := newNamedPerson(t, api, "Example Newcomer", "new.person@example.test")
	rec = preview(t, api, newcomer, created.Token)
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.InvitationPreview](t, rec); p.TenantName != tm.tenant.Name || p.TenantKind != oapi.TenantKindOffice || p.Role != oapi.RoleStaff || !p.ExpiresAt.Equal(inv.ExpiresAt) {
		t.Errorf("preview = %+v, want the office's name and kind and the staff role", p)
	}

	rec = accept(t, api, newcomer, created.Token)
	requireStatus(t, rec, http.StatusOK)
	if joined := decode[oapi.Tenant](t, rec); joined.Id != tm.tenant.Id || joined.Role != oapi.RoleStaff || joined.Kind != oapi.TenantKindOffice {
		t.Errorf("accepted into %+v, want the office as staff", joined)
	}

	// On the team, and able to work in the tenant.
	if got := decode[oapi.Tenant](t, call(t, api, newcomer, http.MethodGet, "/v1/tenants/"+tm.tenant.Id.String(), nil)); got.Role != oapi.RoleStaff {
		t.Errorf("the newcomer's role is %q, want staff", got.Role)
	}
	var newMemberID uuid.UUID
	for _, m := range listMembers(t, api, tm.tenant.Id, owner, "").Data {
		if m.UserId == newcomer.id {
			newMemberID = m.Id
			if m.Role != oapi.RoleStaff || m.DisplayName != "Example Newcomer" {
				t.Errorf("on the team as %+v", m)
			}
		}
	}
	if newMemberID == uuid.Nil {
		t.Fatal("the newcomer is not on the team")
	}

	// Used up.
	requireError(t, accept(t, api, newcomer, created.Token), http.StatusNotFound, apierror.NotFound)
	requireError(t, preview(t, api, newcomer, created.Token), http.StatusNotFound, apierror.NotFound)
	if list := pendingInvitations(t, api, tm.tenant.Id, owner); len(list) != 0 {
		t.Errorf("%d invitations still pending", len(list))
	}

	invited := eventsAbout(t, tm.tenant.Id, owner, "invitation")
	if len(invited) != 1 || invited[0].action != "member.invited" || invited[0].actor != owner.id || invited[0].entity != inv.Id ||
		!sameMetadata(invited[0].metadata, map[string]any{"role": "staff", "delivery": "link"}) {
		t.Errorf("invitation audit = %+v, want one member.invited by the owner", invited)
	}
	joined := memberEvents(t, tm.tenant.Id, owner)
	want := map[string]any{"user_id": newcomer.id.String(), "role": "staff", "invitation_id": inv.Id.String(), "rejoined": false}
	if len(joined) != 1 || joined[0].action != "member.joined" || joined[0].actor != newcomer.id || joined[0].entity != newMemberID ||
		!sameMetadata(joined[0].metadata, want) {
		t.Errorf("membership audit = %+v, want one member.joined by the newcomer with %v", joined, want)
	}
}

func TestWhoMayInvite(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)

	tests := []struct {
		name   string
		actor  string
		role   string
		status int
	}{
		{"an owner invites an owner", "owner", "owner", http.StatusCreated},
		{"an owner invites an admin", "owner", "admin", http.StatusCreated},
		{"an admin invites an admin", "admin", "admin", http.StatusCreated},
		{"an admin invites staff", "admin", "staff", http.StatusCreated},
		{"an admin invites a volunteer", "admin", "volunteer", http.StatusCreated},
		{"an admin may not invite an owner", "admin", "owner", http.StatusForbidden},
		{"staff may not invite", "staff", "volunteer", http.StatusForbidden},
		{"a volunteer may not invite", "volunteer", "volunteer", http.StatusForbidden},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			email := fmt.Sprintf("case-%d@example.test", i)
			rec := call(t, api, tm.people[tt.actor], http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": email, "role": tt.role})
			if tt.status == http.StatusCreated {
				requireStatus(t, rec, http.StatusCreated)
				return
			}
			requireError(t, rec, tt.status, apierror.PermissionDenied)
		})
	}

	t.Run("staff and volunteers may not see invitations", func(t *testing.T) {
		for _, role := range []string{"staff", "volunteer"} {
			requireError(t, call(t, api, tm.people[role], http.MethodGet, invitationsPath(tm.tenant.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		}
	})

	t.Run("permission comes before validation", func(t *testing.T) {
		requireError(t, call(t, api, tm.people["staff"], http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": "not an address", "role": "nobody"}),
			http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("anyone outside the tenant gets 404", func(t *testing.T) {
		requireError(t, call(t, api, newPerson(t, api), http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": "x@example.test", "role": "staff"}),
			http.StatusNotFound, apierror.NotFound)
	})

	if n := len(pendingInvitations(t, api, tm.tenant.Id, tm.people["owner"])); n != 5 {
		t.Errorf("%d invitations pending, want the 5 that were allowed", n)
	}
}

func TestInvitationValidation(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]

	tests := []struct {
		name  string
		body  map[string]any
		field string
		code  apierror.DetailCode
	}{
		{"no address", map[string]any{"role": "staff"}, "email", apierror.DetailRequired},
		{"no @", map[string]any{"email": "no-at-sign", "role": "staff"}, "email", apierror.DetailInvalid},
		{"two @", map[string]any{"email": "sam@two@example.test", "role": "staff"}, "email", apierror.DetailInvalid},
		{"a space", map[string]any{"email": "sam example@example.test", "role": "staff"}, "email", apierror.DetailInvalid},
		{"too long", map[string]any{"email": strings.Repeat("a", 310) + "@example.test", "role": "staff"}, "email", apierror.DetailInvalid},
		{"no role", map[string]any{"email": "sam@example.test"}, "role", apierror.DetailRequired},
		{"an unknown role", map[string]any{"email": "sam@example.test", "role": "superuser"}, "role", apierror.DetailInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := call(t, api, owner, http.MethodPost, invitationsPath(tm.tenant.Id), tt.body)
			e := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
			if e.Details == nil || len(*e.Details) != 1 || *(*e.Details)[0].Field != tt.field || (*e.Details)[0].Code != tt.code {
				t.Errorf("details = %s, want %s %s", rec.Body.String(), tt.field, tt.code)
			}
		})
	}
	if n := len(pendingInvitations(t, api, tm.tenant.Id, owner)); n != 0 {
		t.Errorf("an invalid invitation left %d behind", n)
	}
}

func TestInvitingSomeoneOnTheTeam(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]

	// newTeam's members have verified addresses such as staff@example.test.
	for _, email := range []string{"staff@example.test", "STAFF@Example.Test", "admin@example.test"} {
		requireError(t, call(t, api, owner, http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": email, "role": "admin"}),
			http.StatusConflict, apierror.AlreadyMember)
	}

	t.Run("a removed member may be invited back, and returns with the new role", func(t *testing.T) {
		requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tm.tenant.Id, tm.ids["staff"]), nil), http.StatusNoContent)
		created := invite(t, api, tm.people["admin"], tm.tenant.Id, "staff@example.test", "admin")

		rec := accept(t, api, tm.people["staff"], created.Token)
		requireStatus(t, rec, http.StatusOK)
		if got := decode[oapi.Tenant](t, rec); got.Role != oapi.RoleAdmin {
			t.Errorf("rejoined as %q, want admin", got.Role)
		}
		// The same membership as before, brought back.
		if got := roles(t, api, tm, owner)[tm.ids["staff"]]; got != "admin" {
			t.Errorf("the old membership's role is %q, want admin", got)
		}
		events := memberEvents(t, tm.tenant.Id, owner)
		if last := events[len(events)-1]; last.action != "member.joined" || last.metadata["rejoined"] != true {
			t.Errorf("last audit event = %+v, want member.joined with rejoined true", last)
		}
	})

	t.Run("someone who joins another way before accepting gets 409", func(t *testing.T) {
		latecomer := newNamedPerson(t, api, "Example Latecomer", "latecomer@example.test")
		created := invite(t, api, owner, tm.tenant.Id, "latecomer@example.test", "staff")
		addMember(t, tm.tenant.Id, owner, latecomer, "volunteer", "active")
		requireError(t, accept(t, api, latecomer, created.Token), http.StatusConflict, apierror.AlreadyMember)
		// The invitation is still there, for an owner or admin to revoke.
		if list := pendingInvitations(t, api, tm.tenant.Id, owner); len(list) != 1 || list[0].Id != created.Invitation.Id {
			t.Errorf("pending = %+v, want the latecomer's invitation", list)
		}
	})

	t.Run("a suspended member may be invited but cannot accept", func(t *testing.T) {
		suspended := newNamedPerson(t, api, "Example Suspended", "suspended@example.test")
		addMember(t, tm.tenant.Id, owner, suspended, "staff", "suspended")
		created := invite(t, api, owner, tm.tenant.Id, "suspended@example.test", "staff")
		requireError(t, accept(t, api, suspended, created.Token), http.StatusConflict, apierror.AlreadyMember)
	})
}

func TestInvitingAgainReplaces(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin := tm.people["owner"], tm.people["admin"]
	invitee := newNamedPerson(t, api, "Example Invitee", "invitee@example.test")

	first := invite(t, api, owner, tm.tenant.Id, "invitee@example.test", "staff")
	second := invite(t, api, admin, tm.tenant.Id, "Invitee@Example.test", "volunteer")

	requireError(t, preview(t, api, invitee, first.Token), http.StatusNotFound, apierror.NotFound)
	if list := pendingInvitations(t, api, tm.tenant.Id, owner); len(list) != 1 || list[0].Id != second.Invitation.Id {
		t.Errorf("pending = %+v, want only the second invitation", list)
	}
	events := eventsAbout(t, tm.tenant.Id, owner, "invitation")
	if len(events) != 2 {
		t.Fatalf("audit = %+v, want two member.invited", events)
	}
	if replaced, _ := events[1].metadata["replaced"].([]any); len(replaced) != 1 || replaced[0] != first.Invitation.Id.String() {
		t.Errorf("the second invitation's audit = %v, want it to name the first as replaced", events[1].metadata)
	}

	t.Run("an admin may not replace an invitation to be an owner", func(t *testing.T) {
		ownerInvite := invite(t, api, owner, tm.tenant.Id, "future.owner@example.test", "owner")
		requireError(t, call(t, api, admin, http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": "future.owner@example.test", "role": "staff"}),
			http.StatusForbidden, apierror.PermissionDenied)
		futureOwner := newNamedPerson(t, api, "Example Future Owner", "future.owner@example.test")
		requireStatus(t, preview(t, api, futureOwner, ownerInvite.Token), http.StatusOK)
	})

	requireStatus(t, accept(t, api, invitee, second.Token), http.StatusOK)
}

// Every way an invitation can be out of reach gets the same 404, byte for
// byte, so a caller learns nothing about tokens or addresses.
func TestOnlyTheInvitedAddressCanAccept(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	created := invite(t, api, tm.people["owner"], tm.tenant.Id, "invitee@example.test", "staff")

	unverified := func() person {
		subject := newSubject()
		api.idp.SetProfile(subject, authtest.Profile{Email: "invitee@example.test", EmailVerified: false, Name: "Example Unverified"})
		token := api.idp.Sign(t, authtest.Token{Subject: subject})
		return person{id: me(t, api, token).Id, token: token}
	}()
	someone := newNamedPerson(t, api, "Example Someone", "someone@example.test")
	random := make([]byte, 32)
	_, _ = rand.Read(random)

	cases := map[string]struct {
		p     person
		token string
	}{
		"another verified address":       {someone, created.Token},
		"the address, not verified":      {unverified, created.Token},
		"no address at all":              {newPerson(t, api), created.Token},
		"a token too short":              {someone, "abc"},
		"a token of the wrong length":    {someone, created.Token[:40]},
		"a token nobody issued":          {someone, base64.RawURLEncoding.EncodeToString(random)},
		"a team member, not the invitee": {tm.people["admin"], created.Token},
	}
	var bodies []string
	for name, c := range cases {
		for op, rec := range map[string]*httptest.ResponseRecorder{
			"preview": preview(t, api, c.p, c.token),
			"accept":  accept(t, api, c.p, c.token),
		} {
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s, %s: status %d (%s), want 404", name, op, rec.Code, rec.Body.String())
			}
			bodies = append(bodies, rec.Body.String())
		}
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Errorf("404 bodies differ:\n%s\n%s", bodies[0], b)
		}
	}

	t.Run("a missing token is a validation error", func(t *testing.T) {
		for _, body := range []any{map[string]any{}, map[string]any{"token": ""}} {
			for _, path := range []string{"/v1/invitations/preview", "/v1/invitations/accept"} {
				e := requireError(t, call(t, api, someone, http.MethodPost, path, body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
				if e.Details == nil || *(*e.Details)[0].Field != "token" {
					t.Errorf("%s: details %+v, want token", path, e.Details)
				}
			}
		}
	})

	t.Run("signing in is still required", func(t *testing.T) {
		requireError(t, accept(t, api, person{}, created.Token), http.StatusUnauthorized, apierror.Unauthenticated)
	})

	// None of that used the invitation up.
	invitee := newNamedPerson(t, api, "Example Invitee", "invitee@example.test")
	requireStatus(t, accept(t, api, invitee, created.Token), http.StatusOK)
}

func TestExpiredAndRevokedInvitations(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin := tm.people["owner"], tm.people["admin"]

	t.Run("an expired invitation is gone, and the address may be invited again", func(t *testing.T) {
		invitee := newNamedPerson(t, api, "Example Late", "late@example.test")
		created := invite(t, api, owner, tm.tenant.Id, "late@example.test", "staff")
		inTenantAs(t, tm.tenant.Id, owner, "UPDATE invitations SET expires_at = now() - interval '1 minute' WHERE id = $1", created.Invitation.Id)

		requireError(t, preview(t, api, invitee, created.Token), http.StatusNotFound, apierror.NotFound)
		requireError(t, accept(t, api, invitee, created.Token), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, created.Invitation.Id), nil), http.StatusNotFound, apierror.NotFound)
		if n := len(pendingInvitations(t, api, tm.tenant.Id, owner)); n != 0 {
			t.Errorf("%d pending, want the expired one left out", n)
		}

		again := invite(t, api, owner, tm.tenant.Id, "late@example.test", "staff")
		requireStatus(t, accept(t, api, invitee, again.Token), http.StatusOK)
	})

	t.Run("a revoked invitation is gone at once", func(t *testing.T) {
		invitee := newNamedPerson(t, api, "Example Revoked", "revoked@example.test")
		created := invite(t, api, owner, tm.tenant.Id, "revoked@example.test", "staff")

		rec := call(t, api, admin, http.MethodDelete, invitationPath(tm.tenant.Id, created.Invitation.Id), nil)
		requireStatus(t, rec, http.StatusNoContent)
		requireError(t, accept(t, api, invitee, created.Token), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, admin, http.MethodDelete, invitationPath(tm.tenant.Id, created.Invitation.Id), nil), http.StatusNotFound, apierror.NotFound)

		events := eventsAbout(t, tm.tenant.Id, owner, "invitation")
		last := events[len(events)-1]
		if last.action != "invitation.revoked" || last.actor != admin.id || last.entity != created.Invitation.Id {
			t.Errorf("last audit event = %+v, want invitation.revoked by the admin", last)
		}
	})

	t.Run("who may revoke", func(t *testing.T) {
		ownerInvite := invite(t, api, owner, tm.tenant.Id, "next.owner@example.test", "owner")
		staffInvite := invite(t, api, owner, tm.tenant.Id, "next.staff@example.test", "staff")

		requireError(t, call(t, api, admin, http.MethodDelete, invitationPath(tm.tenant.Id, ownerInvite.Invitation.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, tm.people["staff"], http.MethodDelete, invitationPath(tm.tenant.Id, staffInvite.Invitation.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireStatus(t, call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, ownerInvite.Invitation.Id), nil), http.StatusNoContent)

		other := newTeam(t, api)
		theirs := invite(t, api, other.people["owner"], other.tenant.Id, "theirs@example.test", "staff")
		requireError(t, call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, theirs.Invitation.Id), nil), http.StatusNotFound, apierror.NotFound)
		if n := len(pendingInvitations(t, api, other.tenant.Id, other.people["owner"])); n != 1 {
			t.Errorf("the other tenant has %d pending, want its invitation untouched", n)
		}
	})

	t.Run("an invitation from a deleted tenant is gone", func(t *testing.T) {
		doomed := newTeam(t, api)
		invitee := newNamedPerson(t, api, "Example Doomed", "doomed@example.test")
		created := invite(t, api, doomed.people["owner"], doomed.tenant.Id, "doomed@example.test", "staff")
		inTenantAs(t, doomed.tenant.Id, doomed.people["owner"], "UPDATE tenants SET deleted_at = now() WHERE id = $1", doomed.tenant.Id)
		requireError(t, preview(t, api, invitee, created.Token), http.StatusNotFound, apierror.NotFound)
		requireError(t, accept(t, api, invitee, created.Token), http.StatusNotFound, apierror.NotFound)
	})
}

// Inside a tenant, invitations_invitee_select also shows the caller the
// invitations other tenants sent to their own address. The tenant's own
// queries must filter them out.
func TestInvitationsAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm, other := newTeam(t, api), newTeam(t, api)
	// An admin of tm with an address of their own: every newTeam has an
	// admin@example.test, so the other team would see that one as its
	// own member and refuse to invite it.
	admin := newNamedPerson(t, api, "Example Crosser", "crosser@example.test")
	addMember(t, tm.tenant.Id, tm.people["owner"], admin, "admin", "active")

	theirs := invite(t, api, other.people["owner"], other.tenant.Id, "crosser@example.test", "staff")
	ours := invite(t, api, admin, tm.tenant.Id, "ours@example.test", "staff")

	if list := pendingInvitations(t, api, tm.tenant.Id, admin); len(list) != 1 || list[0].Id != ours.Invitation.Id {
		t.Errorf("tenant A lists %+v, want only its own invitation", list)
	}
	requireError(t, call(t, api, admin, http.MethodDelete, invitationPath(tm.tenant.Id, theirs.Invitation.Id), nil), http.StatusNotFound, apierror.NotFound)

	// The admin may still accept the other tenant's invitation for
	// themselves, and then belongs to both.
	requireStatus(t, accept(t, api, admin, theirs.Token), http.StatusOK)
	if list := decode[oapi.TenantList](t, call(t, api, admin, http.MethodGet, "/v1/tenants", nil)); len(list.Data) != 2 {
		t.Errorf("the admin lists %d tenants, want 2", len(list.Data))
	}
}

func TestInvitationLimit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]

	var first invited
	for i := range tenants.MaxPendingInvitations {
		created := invite(t, api, owner, tm.tenant.Id, fmt.Sprintf("invitee-%d@example.test", i), "volunteer")
		if i == 0 {
			first = created
		}
	}
	requireError(t, call(t, api, owner, http.MethodPost, invitationsPath(tm.tenant.Id), map[string]any{"email": "one-too-many@example.test", "role": "volunteer"}),
		http.StatusConflict, apierror.TooManyInvitations)

	// Inviting an address again replaces its invitation, so it does not
	// count against the limit.
	invite(t, api, owner, tm.tenant.Id, "invitee-0@example.test", "staff")

	requireStatus(t, call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, first.Invitation.Id), nil), http.StatusNotFound)
	list := pendingInvitations(t, api, tm.tenant.Id, owner)
	requireStatus(t, call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, list[0].Id), nil), http.StatusNoContent)
	invite(t, api, owner, tm.tenant.Id, "one-too-many@example.test", "volunteer")
}

// How a platform admin onboards an office (docs/before-launch.md): create
// it, invite the office's own owner, and leave once they have joined.
func TestOnboardingAnOffice(t *testing.T) {
	api := newAPI(t, auth.Options{})
	platformAdmin := newPlatformAdmin(t, api)
	office := createTenantOfKind(t, api, platformAdmin, "Example Constituency Office", oapi.TenantKindOffice)

	created := invite(t, api, platformAdmin, office.Id, "office.manager@example.test", "owner")
	manager := newNamedPerson(t, api, "Example Office Manager", "office.manager@example.test")
	requireStatus(t, accept(t, api, manager, created.Token), http.StatusOK)

	var adminMember uuid.UUID
	for _, m := range listMembers(t, api, office.Id, manager, "").Data {
		if m.UserId == platformAdmin.id {
			adminMember = m.Id
		}
	}
	requireStatus(t, call(t, api, platformAdmin, http.MethodDelete, memberPath(office.Id, adminMember), nil), http.StatusNoContent)

	requireError(t, call(t, api, platformAdmin, http.MethodGet, "/v1/tenants/"+office.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	team := listMembers(t, api, office.Id, manager, "").Data
	if len(team) != 1 || team[0].UserId != manager.id || team[0].Role != oapi.RoleOwner {
		t.Errorf("after onboarding the team is %+v, want only the manager, as owner", team)
	}
}

// Accepting and revoking at the same moment: the tenant's lock makes one
// of them win, and the other finds nothing to act on.
func TestAcceptAndRevokeAtOnce(t *testing.T) {
	api := newAPI(t, auth.Options{})
	for i := range 5 {
		tm := newTeam(t, api)
		owner := tm.people["owner"]
		email := fmt.Sprintf("racer-%d@example.test", i)
		invitee := newNamedPerson(t, api, "Example Racer", email)
		created := invite(t, api, owner, tm.tenant.Id, email, "staff")

		var acceptCode, revokeCode int
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			<-start
			acceptCode = accept(t, api, invitee, created.Token).Code
		})
		wg.Go(func() {
			<-start
			revokeCode = call(t, api, owner, http.MethodDelete, invitationPath(tm.tenant.Id, created.Invitation.Id), nil).Code
		})
		close(start)
		wg.Wait()

		member := false
		for _, m := range listMembers(t, api, tm.tenant.Id, owner, "").Data {
			member = member || m.UserId == invitee.id
		}
		switch {
		case acceptCode == http.StatusOK && revokeCode == http.StatusNotFound && member:
		case acceptCode == http.StatusNotFound && revokeCode == http.StatusNoContent && !member:
		default:
			t.Errorf("accept %d, revoke %d, on the team %v: want exactly one to win", acceptCode, revokeCode, member)
		}
	}
}

// TestEmailedInvitations: on a server that sends email, Writ emails the
// link in English and French, and the response has no token.
func TestEmailedInvitations(t *testing.T) {
	api := newAPIWith(t, auth.Options{}, tenants.Options{EmailInvitations: true})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	owner := tm.people["owner"]
	const address = "sam.emailed@example.test"

	created := invite(t, api, tm.people["admin"], tm.tenant.Id, address, "staff")
	if created.Token != "" || created.Invitation.Delivery != oapi.InvitationDeliveryEmail {
		t.Errorf("created %+v, want no token, emailed", created)
	}
	mail := waitForMail(t, box, address, 1)[0]
	token := linkToken(t, mail.Text, "/en/invite#")
	if fr := linkToken(t, mail.Text, "/fr/invite#"); fr != token {
		t.Errorf("the French link has another token")
	}
	if mail.FromName != "Writ" || mail.From != "mail@example.test" || mail.Unsubscribe != "" ||
		!strings.Contains(mail.Subject, tm.tenant.Name) || mail.Tags["invitation"] != created.Invitation.Id.String() ||
		!strings.Contains(mail.Text, "Example admin invited you to join the team of Example Office") || !strings.Contains(mail.Text, "vous invite") ||
		!strings.Contains(mail.HTML, "/fr/invite#"+token) {
		t.Errorf("the email = %+v", mail)
	}
	// English first: the office's language.
	if strings.Index(mail.Text, "/en/invite#") > strings.Index(mail.Text, "/fr/invite#") {
		t.Error("the English part should come first")
	}
	waitFor(t, "the invitation to be marked emailed", func() bool {
		list := pendingInvitations(t, api, tm.tenant.Id, owner)
		return len(list) == 1 && list[0].EmailedAt != nil
	})

	// The link works.
	sam := newNamedPerson(t, api, "Sam Emailed", address)
	requireStatus(t, accept(t, api, sam, token), http.StatusOK)

	// A link instead of an email, when asked.
	link := inviteWith(t, api, owner, tm.tenant.Id, map[string]any{"email": "robin.link@example.test", "role": "volunteer", "send_email": false})
	if link.Token == "" || link.Invitation.Delivery != oapi.InvitationDeliveryLink {
		t.Errorf("a link = %+v", link)
	}

	// Inviting again sends a new email, and the first link stops working.
	again := "alex.again@example.test"
	invite(t, api, owner, tm.tenant.Id, again, "staff")
	first := linkToken(t, waitForMail(t, box, again, 1)[0].Text, "/en/invite#")
	invite(t, api, owner, tm.tenant.Id, again, "admin")
	second := linkToken(t, waitForMail(t, box, again, 2)[1].Text, "/en/invite#")
	alex := newNamedPerson(t, api, "Alex Again", again)
	requireError(t, preview(t, api, alex, first), http.StatusNotFound, apierror.NotFound)
	rec := preview(t, api, alex, second)
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.InvitationPreview](t, rec); p.Role != oapi.RoleAdmin {
		t.Errorf("the second invitation = %+v", p)
	}
	if n := len(box.to("robin.link@example.test")); n != 0 {
		t.Errorf("a link invitation was emailed %d times", n)
	}
}

// linkToken returns the token after marker in a message's text.
func linkToken(t *testing.T, text, marker string) string {
	t.Helper()
	i := strings.Index(text, marker)
	if i < 0 {
		t.Fatalf("no %q link in the email", marker)
	}
	rest := text[i+len(marker):]
	if j := strings.IndexAny(rest, " \r\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// Someone invited, who has no account yet, may make one while sign-up is
// closed: Invited is what the sign-in pages ask (decision 0069).
func TestInvited(t *testing.T) {
	ctx := t.Context()
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner := tm.people["owner"]
	service := tenants.NewService(db.App, tenants.Options{})
	check := func(why, token, email string, want bool) {
		t.Helper()
		if got, err := service.Invited(ctx, token, email); err != nil || got != want {
			t.Errorf("%s: invited = %v, %v, want %v", why, got, err, want)
		}
	}
	email := uniqueEmail("invited")
	inv := invite(t, api, owner, tm.tenant.Id, email, "staff")
	check("the address invited", inv.Token, email, true)
	check("in capitals", inv.Token, strings.ToUpper(email), true)
	check("another address", inv.Token, "other@example.test", false)
	check("no token", "", email, false)
	check("not a token", "nope", email, false)
	check("another token", base64.RawURLEncoding.EncodeToString(make([]byte, 32)), email, false)

	set := func(sql string, id uuid.UUID) {
		t.Helper()
		if _, err := db.Superuser.Exec(ctx, sql, id); err != nil {
			t.Fatal(err)
		}
	}
	set("UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() - interval '1 hour' WHERE id = $1", tm.tenant.Id)
	check("a read-only workspace", inv.Token, email, false)
	set("UPDATE tenants SET billing_status = 'comped', trial_ends_at = NULL WHERE id = $1", tm.tenant.Id)
	set("UPDATE tenants SET deleted_at = now() WHERE id = $1", tm.tenant.Id)
	check("a deleted workspace", inv.Token, email, false)
	set("UPDATE tenants SET deleted_at = NULL WHERE id = $1", tm.tenant.Id)
	set("UPDATE invitations SET expires_at = now() - interval '1 hour' WHERE id = $1", inv.Invitation.Id)
	check("expired", inv.Token, email, false)
	set("UPDATE invitations SET expires_at = now() + interval '1 hour' WHERE id = $1", inv.Invitation.Id)
	check("again", inv.Token, email, true)

	again := invite(t, api, owner, tm.tenant.Id, email, "staff")
	check("replaced", inv.Token, email, false)
	newcomer := newNamedPerson(t, api, "Example Newcomer", email)
	requireStatus(t, accept(t, api, newcomer, again.Token), http.StatusOK)
	check("accepted", again.Token, email, false)
}
