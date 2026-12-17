package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// These tests work invitation email jobs one at a time, in the test, so
// that what happens before a job runs, and between its tries, is under
// the test's control. No worker runs; the jobs the API queued are deleted
// when the test ends, so that no later test's worker takes them.

// emailTeam is a team on a server that emails invitations, with no worker.
func emailTeam(t *testing.T) (*testAPI, team) {
	t.Helper()
	api := newAPIWith(t, auth.Options{}, tenants.Options{EmailInvitations: true})
	tm := newTeam(t, api)
	t.Cleanup(func() {
		_, err := db.Superuser.Exec(context.Background(),
			"DELETE FROM river.river_job WHERE kind = 'invitation.email' AND args->>'tenant_id' = $1", tm.tenant.Id.String())
		if err != nil {
			t.Errorf("deleting the test's jobs: %v", err)
		}
	})
	return api, tm
}

// workInvitationEmail works an invitation's email job once, as the worker
// would, with the given provider and database.
func workInvitationEmail(t *testing.T, sender messaging.Sender, conn database.Beginner, tenantID, invitationID uuid.UUID) error {
	t.Helper()
	w := &messaging.InvitationWorker{DB: conn, Mailer: messaging.Mailer{
		Sender: sender, From: "mail@example.test", APIURL: "https://api.example.test", WebURL: "https://app.example.test",
	}}
	return w.Work(t.Context(), &river.Job[tenants.InvitationEmailArgs]{
		Args: tenants.InvitationEmailArgs{TenantID: tenantID, InvitationID: invitationID},
	})
}

// scriptedSender records every message it is given and answers each with
// the next of errs (nil: taken), then takes the rest.
type scriptedSender struct {
	mu    sync.Mutex
	errs  []error
	tried []messaging.Email
}

func (s *scriptedSender) Send(_ context.Context, e messaging.Email) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tried = append(s.tried, e)
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		if err != nil {
			return "", err
		}
	}
	return "provider-" + uuid.NewString(), nil
}

func (s *scriptedSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tried)
}

// failingBegin fails the nth transaction begun, as a database that went
// away for a moment would.
type failingBegin struct {
	database.Beginner
	n     int32
	calls atomic.Int32
}

func (f *failingBegin) Begin(ctx context.Context) (pgx.Tx, error) {
	if f.calls.Add(1) == f.n {
		return nil, errors.New("the database is unreachable")
	}
	return f.Beginner.Begin(ctx)
}

// TestInvitationEmailKeepsTheTokenOut: the job's arguments are the tenant
// and the invitation, nothing else; the token emailed is in neither the
// job nor the database, which holds only its hash.
func TestInvitationEmailKeepsTheTokenOut(t *testing.T) {
	api, tm := emailTeam(t)
	const address = "kept.out@example.test"
	created := invite(t, api, tm.people["admin"], tm.tenant.Id, address, "staff")
	id := created.Invitation.Id

	var jobID int64
	var args []byte
	err := db.Superuser.QueryRow(t.Context(),
		"SELECT id, args FROM river.river_job WHERE kind = 'invitation.email' AND args->>'invitation_id' = $1", id.String()).Scan(&jobID, &args)
	if err != nil {
		t.Fatalf("the job: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(args, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 || fields["tenant_id"] != tm.tenant.Id.String() || fields["invitation_id"] != id.String() {
		t.Errorf("the job's arguments = %s, want the tenant and invitation ids only", args)
	}
	if bytes.Contains(bytes.ToLower(args), []byte(address)) {
		t.Error("the job's arguments hold the address")
	}

	box := &outbox{}
	if err := workInvitationEmail(t, box, db.App, tm.tenant.Id, id); err != nil {
		t.Fatal(err)
	}
	token := linkToken(t, box.only(t, address).Text, "/en/invite#")

	// The whole job row, the invitation row and the tenant's audit log:
	// no token anywhere.
	var jobRow, invitationRow, auditRows string
	var hash []byte
	if err := db.Superuser.QueryRow(t.Context(), "SELECT j::text FROM river.river_job j WHERE id = $1", jobID).Scan(&jobRow); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(t.Context(), "SELECT i::text, token_hash FROM invitations i WHERE id = $1", id).Scan(&invitationRow, &hash); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT coalesce(string_agg(a::text, ' '), '') FROM audit_log a WHERE tenant_id = $1", tm.tenant.Id).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"the job": jobRow, "the invitation": invitationRow, "the audit log": auditRows} {
		if strings.Contains(text, token) || strings.Contains(text, base64.StdEncoding.EncodeToString(raw)) {
			t.Errorf("%s holds the token", name)
		}
	}
	if strings.Contains(strings.ToLower(auditRows), address) || strings.Contains(strings.ToLower(jobRow), address) {
		t.Error("the job or the audit log holds the address")
	}
	if sum := sha256.Sum256(raw); !bytes.Equal(hash, sum[:]) || bytes.Equal(hash, raw) {
		t.Error("the invitation does not hold the token's hash")
	}

	// The send is audited, by the system, with ids and the role.
	want := "invitation.emailed by " + uuid.Nil.String()
	if !slices.ContainsFunc(auditActions(t, tm.tenant.Id, tm.people["owner"]), func(a string) bool {
		return strings.HasPrefix(a, want) && strings.Contains(a, tm.people["admin"].id.String()) && strings.Contains(a, `"role": "staff"`)
	}) {
		t.Errorf("no %q event", want)
	}
	// And the link works.
	requireStatus(t, preview(t, api, newNamedPerson(t, api, "Example Kept", address), token), http.StatusOK)
}

// TestInvitationEmailAfterChanges: what happened before the job ran
// decides what it sends.
func TestInvitationEmailAfterChanges(t *testing.T) {
	api, tm := emailTeam(t)
	owner := tm.people["owner"]
	tenant := tm.tenant.Id
	box := &outbox{}

	// Revoked before the job runs: nothing is sent.
	revoked := invite(t, api, owner, tenant, "revoked.first@example.test", "staff")
	requireStatus(t, call(t, api, owner, http.MethodDelete, invitationPath(tenant, revoked.Invitation.Id), nil), http.StatusNoContent)
	if err := workInvitationEmail(t, box, db.App, tenant, revoked.Invitation.Id); err != nil {
		t.Fatal(err)
	}
	if box.count() != 0 {
		t.Errorf("%d sent for a revoked invitation", box.count())
	}

	// Invited again before the first job runs: only the new invitation is
	// sent, once.
	const again = "invited.twice@example.test"
	first := invite(t, api, owner, tenant, again, "staff")
	second := invite(t, api, owner, tenant, again, "admin")
	for _, id := range []uuid.UUID{first.Invitation.Id, second.Invitation.Id, second.Invitation.Id} {
		if err := workInvitationEmail(t, box, db.App, tenant, id); err != nil {
			t.Fatal(err)
		}
	}
	mail := box.only(t, again)
	if mail.Tags["invitation"] != second.Invitation.Id.String() {
		t.Errorf("sent for %s, want the second invitation", mail.Tags["invitation"])
	}
	rec := preview(t, api, newNamedPerson(t, api, "Example Twice", again), linkToken(t, mail.Text, "/en/invite#"))
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.InvitationPreview](t, rec); p.Role != oapi.RoleAdmin {
		t.Errorf("the invitation sent = %+v", p)
	}

	// The tenant deleted before the job runs: nothing is sent.
	pending := invite(t, api, owner, tenant, "after.deletion@example.test", "staff")
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET deleted_at = now() WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	if err := workInvitationEmail(t, box, db.App, tenant, pending.Invitation.Id); err != nil {
		t.Fatal(err)
	}
	if n := len(box.to("after.deletion@example.test")); n != 0 {
		t.Errorf("%d sent for a deleted tenant", n)
	}
}

// TestInvitationEmailTries: a send that did not go is tried with a new
// link; one that may have gone is never sent again; one the provider
// refuses for good is recorded.
func TestInvitationEmailTries(t *testing.T) {
	api, tm := emailTeam(t)
	owner := tm.people["owner"]
	tenant := tm.tenant.Id

	t.Run("the provider is down, then back", func(t *testing.T) {
		const address = "tried.again@example.test"
		created := invite(t, api, owner, tenant, address, "staff")
		sender := &scriptedSender{errs: []error{errors.New("the provider is down")}}
		if err := workInvitationEmail(t, sender, db.App, tenant, created.Invitation.Id); err == nil {
			t.Fatal("no error from a provider that is down")
		}
		if err := workInvitationEmail(t, sender, db.App, tenant, created.Invitation.Id); err != nil {
			t.Fatal(err)
		}
		if sender.count() != 2 {
			t.Fatalf("%d tries, want 2", sender.count())
		}
		old, current := linkToken(t, sender.tried[0].Text, "/en/invite#"), linkToken(t, sender.tried[1].Text, "/en/invite#")
		if old == current {
			t.Fatal("the retry sent the same token")
		}
		p := newNamedPerson(t, api, "Example Retried", address)
		requireError(t, preview(t, api, p, old), http.StatusNotFound, apierror.NotFound)
		requireStatus(t, preview(t, api, p, current), http.StatusOK)
		if inv := findPending(t, api, tenant, owner, created.Invitation.Id); inv.EmailedAt == nil {
			t.Error("not marked emailed")
		}
	})

	t.Run("sent, but recording it fails", func(t *testing.T) {
		const address = "sent.once@example.test"
		created := invite(t, api, owner, tenant, address, "staff")
		box := &outbox{}
		// The first transaction issues the token; the second, which would
		// record the send, cannot begin.
		flaky := &failingBegin{Beginner: db.App, n: 2}
		if err := workInvitationEmail(t, box, flaky, tenant, created.Invitation.Id); err == nil {
			t.Fatal("no error when the send could not be recorded")
		}
		// River tries the job again: nothing more goes.
		if err := workInvitationEmail(t, box, db.App, tenant, created.Invitation.Id); err != nil {
			t.Fatal(err)
		}
		mail := box.only(t, address)
		// The one email's link still works.
		requireStatus(t, preview(t, api, newNamedPerson(t, api, "Example Once", address), linkToken(t, mail.Text, "/en/invite#")), http.StatusOK)
	})

	t.Run("refused for good", func(t *testing.T) {
		const address = "refused@example.test"
		created := invite(t, api, owner, tenant, address, "staff")
		sender := &scriptedSender{errs: []error{messaging.ErrRejected}}
		if err := workInvitationEmail(t, sender, db.App, tenant, created.Invitation.Id); err != nil {
			t.Fatalf("a refusal should not be tried again: %v", err)
		}
		if err := workInvitationEmail(t, sender, db.App, tenant, created.Invitation.Id); err != nil {
			t.Fatal(err)
		}
		if sender.count() != 1 {
			t.Errorf("%d tries, want 1", sender.count())
		}
		inv := findPending(t, api, tenant, owner, created.Invitation.Id)
		if inv.EmailRejectedAt == nil || inv.EmailedAt != nil {
			t.Errorf("after a refusal = %+v", inv)
		}
		want := "invitation.email_rejected by " + uuid.Nil.String()
		if !slices.ContainsFunc(auditActions(t, tenant, owner), func(a string) bool { return strings.HasPrefix(a, want) }) {
			t.Errorf("no %q event", want)
		}
	})
}

// TestInvitationEmailChecksTheInviter: someone who may no longer invite to
// the role sends nothing, and the invitation is revoked. The roles are
// changed behind the API's back here, so that only the job's own check
// stands between them and the email.
func TestInvitationEmailChecksTheInviter(t *testing.T) {
	api, tm := emailTeam(t)
	owner, admin := tm.people["owner"], tm.people["admin"]
	tenant := tm.tenant.Id
	second := newNamedPerson(t, api, "Example Second Owner", "second.owner@example.test")
	secondID := addMember(t, tenant, owner, second, "owner", "active")
	box := &outbox{}

	fromAdmin := invite(t, api, admin, tenant, "from.admin@example.test", "staff")
	toOwner := invite(t, api, second, tenant, "to.owner@example.test", "owner")
	allowed := invite(t, api, owner, tenant, "still.allowed@example.test", "staff")
	inTenantAs(t, tenant, owner, "UPDATE memberships SET role = 'staff' WHERE id = $1", tm.ids["admin"])
	inTenantAs(t, tenant, owner, "UPDATE memberships SET role = 'admin' WHERE id = $1", secondID)

	for _, id := range []uuid.UUID{fromAdmin.Invitation.Id, toOwner.Invitation.Id, allowed.Invitation.Id} {
		if err := workInvitationEmail(t, box, db.App, tenant, id); err != nil {
			t.Fatal(err)
		}
	}
	if box.count() != 1 || len(box.to("still.allowed@example.test")) != 1 {
		t.Errorf("%d sent, want only the owner's", box.count())
	}
	for _, inv := range pendingInvitations(t, api, tenant, owner) {
		if inv.Id == fromAdmin.Invitation.Id || inv.Id == toOwner.Invitation.Id {
			t.Errorf("invitation to %s is still pending", inv.Email)
		}
	}
	n := 0
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "invitation.revoked by "+uuid.Nil.String()) && strings.Contains(a, `"reason": "inviter_not_allowed"`) {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d revocations audited, want 2", n)
	}
}

// TestLeavingTheTeamRevokesInvitations: a member removed, or given a role
// that may no longer send what they sent, takes their pending
// invitations with them, links included.
func TestLeavingTheTeamRevokesInvitations(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin := tm.people["owner"], tm.people["admin"]
	tenant := tm.tenant.Id
	second := newNamedPerson(t, api, "Example Second Owner", "second.owner@example.test")
	secondID := addMember(t, tenant, owner, second, "owner", "active")

	byAdmin := invite(t, api, admin, tenant, "by.admin@example.test", "volunteer")
	asOwner := invite(t, api, second, tenant, "as.owner@example.test", "owner")
	asStaff := invite(t, api, second, tenant, "as.staff@example.test", "staff")
	byOwner := invite(t, api, owner, tenant, "by.owner@example.test", "staff")

	pending := func() []string {
		var out []string
		for _, inv := range pendingInvitations(t, api, tenant, owner) {
			out = append(out, inv.Email)
		}
		slices.Sort(out)
		return out
	}

	// An owner made an admin: their invitations to be an owner go.
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, secondID), map[string]any{"role": "admin"}), http.StatusOK)
	if got := pending(); !slices.Equal(got, []string{"as.staff@example.test", "by.admin@example.test", "by.owner@example.test"}) {
		t.Errorf("after demoting an owner, pending = %v", got)
	}
	// An admin removed: all of theirs go.
	requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["admin"]), nil), http.StatusNoContent)
	// An admin made staff: all of theirs go.
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, secondID), map[string]any{"role": "staff"}), http.StatusOK)
	if got := pending(); !slices.Equal(got, []string{"by.owner@example.test"}) {
		t.Errorf("pending = %v, want only the remaining owner's", got)
	}
	for _, inv := range []invited{byAdmin, asOwner, asStaff} {
		requireError(t, preview(t, api, newNamedPerson(t, api, "Example Invitee", inv.Invitation.Email), inv.Token), http.StatusNotFound, apierror.NotFound)
	}
	requireStatus(t, preview(t, api, newNamedPerson(t, api, "Example Kept", byOwner.Invitation.Email), byOwner.Token), http.StatusOK)

	reasons := map[string]int{}
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "invitation.revoked by "+owner.id.String()) {
			for _, r := range []string{"inviter_removed", "inviter_role_changed"} {
				if strings.Contains(a, `"reason": "`+r+`"`) {
					reasons[r]++
				}
			}
		}
	}
	if reasons["inviter_removed"] != 1 || reasons["inviter_role_changed"] != 2 {
		t.Errorf("revocations audited = %v", reasons)
	}
}

// findPending returns one of the tenant's pending invitations.
func findPending(t *testing.T, api http.Handler, tenantID uuid.UUID, as person, id uuid.UUID) oapi.Invitation {
	t.Helper()
	for _, inv := range pendingInvitations(t, api, tenantID, as) {
		if inv.Id == id {
			return inv
		}
	}
	t.Fatalf("invitation %s is not pending", id)
	return oapi.Invitation{}
}

// TestInvitationEmailOnTheTenantsClock: the day an emailed invitation
// expires is the day on the clock chosen when the tenant was created
// (Saskatchewan), and on the one an owner changes it to (Newfoundland),
// on the nights clocks change, in both languages.
func TestInvitationEmailOnTheTenantsClock(t *testing.T) {
	api := newAPIWith(t, auth.Options{}, tenants.Options{EmailInvitations: true})
	owner := newPlatformAdmin(t, api)
	rec := call(t, api, owner, http.MethodPost, "/v1/tenants",
		map[string]any{"name": "Example Office", "kind": "office", "time_zone": oapi.AmericaRegina})
	requireStatus(t, rec, http.StatusCreated)
	tenant := decode[oapi.Tenant](t, rec).Id
	t.Cleanup(func() {
		_, err := db.Superuser.Exec(context.Background(),
			"DELETE FROM river.river_job WHERE kind = 'invitation.email' AND args->>'tenant_id' = $1", tenant.String())
		if err != nil {
			t.Errorf("deleting the test's jobs: %v", err)
		}
	})

	box := &outbox{}
	for i, tt := range []struct {
		zone    oapi.TimeZone
		expires string
		en, fr  string // fr: never in the English email
	}{
		// Daylight time has begun in Toronto, and Toronto and UTC already
		// say the 14th; Regina (UTC-6 all year) says 23:30 on the 13th.
		{oapi.AmericaRegina, "2027-03-14T05:30:00Z", "March 13, 2027", "13 mars 2027"},
		// Newfoundland is back on standard time (UTC-3:30): 23:45 on the
		// 7th, where daylight time and UTC say the 8th.
		{oapi.AmericaStJohns, "2027-11-08T03:15:00Z", "November 7, 2027", "7 novembre 2027"},
		{oapi.AmericaStJohns, "2027-11-08T03:45:00Z", "November 8, 2027", "8 novembre 2027"},
	} {
		if tt.zone != oapi.AmericaRegina {
			rec := call(t, api, owner, http.MethodPatch, "/v1/tenants/"+tenant.String(), map[string]any{"time_zone": tt.zone})
			requireStatus(t, rec, http.StatusOK)
		}
		address := fmt.Sprintf("clock%d@example.test", i)
		inv := invite(t, api, owner, tenant, address, "staff")
		_, err := db.Superuser.Exec(t.Context(), "UPDATE invitations SET expires_at = $2 WHERE id = $1", inv.Invitation.Id, tt.expires)
		if err != nil {
			t.Fatal(err)
		}
		if err := workInvitationEmail(t, box, db.App, tenant, inv.Invitation.Id); err != nil {
			t.Fatal(err)
		}
		mail := box.only(t, address)
		// In the office's language, English (decision 0093).
		if want := "The invitation expires on " + tt.en + "."; !strings.Contains(mail.Text, want) || !strings.Contains(mail.HTML, want) {
			t.Errorf("%s, expiring %s: the email lacks %q", tt.zone, tt.expires, want)
		}
		if strings.Contains(mail.Text, tt.fr) {
			t.Errorf("%s: the English email holds French", tt.zone)
		}
	}
}
