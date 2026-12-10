package e2e

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

const billingPath = "/v1/admin/workspace-billing"

// setBilling has a platform administrator comp a workspace or set its
// trial's end.
func setBilling(t *testing.T, api http.Handler, admin person, tenantID uuid.UUID, status string, endsAt *time.Time) {
	t.Helper()
	body := map[string]any{"tenant_id": tenantID, "status": status, "reason": "Ticket 1042"}
	if endsAt != nil {
		body["trial_ends_at"] = endsAt.Format(time.RFC3339Nano)
	}
	requireStatus(t, call(t, api, admin, http.MethodPost, billingPath, body), http.StatusNoContent)
}

func getTenant(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.Tenant {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, tenantPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Tenant](t, rec)
}

func TestNewWorkspacesStartATrial(t *testing.T) {
	// Until Writ has billing, trials are off and new workspaces comped.
	off := newAPI(t, auth.Options{})
	if b := createTenantOfKind(t, off, newPlatformAdmin(t, off), "Example Charity", oapi.TenantKindCharity).Billing; b.Status != oapi.BillingStatusComped {
		t.Errorf("with trials off, billing = %+v, want comped", b)
	}

	api := newAPIWith(t, auth.Options{}, tenants.Options{Trials: true})
	admin := newPlatformAdmin(t, api)
	before := time.Now()
	for _, kind := range []oapi.TenantKind{oapi.TenantKindOffice, oapi.TenantKindAdvocacy, oapi.TenantKindCharity, oapi.TenantKindBusiness} {
		tenant := createTenantOfKind(t, api, admin, "Example "+string(kind), kind)
		b := tenant.Billing
		if b.Status != oapi.BillingStatusTrial || b.ReadOnly || b.TrialEndsAt == nil ||
			b.TrialEndsAt.Before(before.Add(14*24*time.Hour-time.Second)) || b.TrialEndsAt.After(time.Now().Add(14*24*time.Hour)) {
			t.Errorf("%s: billing = %+v, want a 14-day trial", kind, b)
		}
		if got := getTenant(t, api, admin, tenant.Id).Billing; got.Status != b.Status || !got.TrialEndsAt.Equal(*b.TrialEndsAt) {
			t.Errorf("%s: read back %+v", kind, got)
		}
	}
	// A campaign is comped until its terms are settled.
	campaign := createTenantOfKind(t, api, admin, "Example Campaign", oapi.TenantKindCampaign)
	if b := campaign.Billing; b.Status != oapi.BillingStatusComped || b.TrialEndsAt != nil || b.ReadOnly {
		t.Errorf("campaign billing = %+v, want comped", b)
	}
}

func TestReadOnlyWorkspace(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	joinerEmail := uniqueEmail("joiner")
	pending := invite(t, api, owner, tenant, joinerEmail, "staff")

	ended := time.Now().Add(-time.Minute)
	setBilling(t, api, owner, tenant, "trial", &ended)
	if b := getTenant(t, api, staff, tenant).Billing; !b.ReadOnly || b.Status != oapi.BillingStatusTrial {
		t.Fatalf("billing = %+v, want read-only", b)
	}

	// Changes are refused, whoever asks.
	for _, c := range []struct {
		as           person
		method, path string
		body         any
	}{
		{staff, http.MethodPost, peoplePath(tenant), map[string]any{"first_name": "Alex"}},
		{staff, http.MethodPatch, personPath(tenant, sam.Id), map[string]any{"first_name": "Samuel"}},
		{owner, http.MethodDelete, personPath(tenant, sam.Id), nil},
		{owner, http.MethodPatch, tenantPath(tenant), map[string]any{"name": "Renamed"}},
		{owner, http.MethodPost, tenantPath(tenant) + "/invitations", map[string]any{"email": "new@example.test", "role": "staff"}},
	} {
		requireError(t, call(t, api, c.as, c.method, c.path, c.body), http.StatusForbidden, apierror.WorkspaceReadOnly)
	}

	// Reading, searching and exporting still work, and so does leaving.
	requireStatus(t, call(t, api, staff, http.MethodGet, personPath(tenant, sam.Id), nil), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", map[string]any{"query": "Sam"}), http.StatusOK)
	requireStatus(t, call(t, api, owner, http.MethodPost, exportsPath(tenant), map[string]any{"language": "en"}), http.StatusAccepted)
	requireStatus(t, call(t, api, tm.people["volunteer"], http.MethodDelete, memberPath(tenant, tm.ids["volunteer"]), nil), http.StatusNoContent)

	// An invitation made before cannot be taken up: no one new joins.
	joiner := newNamedPerson(t, api, "Example Joiner", joinerEmail)
	requireError(t, accept(t, api, joiner, pending.Token), http.StatusForbidden, apierror.WorkspaceReadOnly)

	// Comped, it works again, and the invitation is still there.
	setBilling(t, api, owner, tenant, "comped", nil)
	if b := getTenant(t, api, staff, tenant).Billing; b.ReadOnly || b.Status != oapi.BillingStatusComped || b.TrialEndsAt != nil {
		t.Errorf("billing = %+v, want comped", b)
	}
	requireStatus(t, call(t, api, staff, http.MethodPatch, personPath(tenant, sam.Id), map[string]any{"first_name": "Samuel"}), http.StatusOK)
	requireStatus(t, accept(t, api, joiner, pending.Token), http.StatusOK)
}

func TestSetWorkspaceBilling(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Charity", oapi.TenantKindCharity)
	owner := tm.people["owner"]
	tenant := tm.tenant.Id
	// An administrator who is not a member of the workspace.
	admin := newPlatformAdmin(t, api)
	later := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)

	t.Run("only platform administrators", func(t *testing.T) {
		member := tm.people["admin"]
		body := map[string]any{"tenant_id": tenant, "status": "comped", "reason": "Ticket 1042"}
		requireError(t, call(t, api, member, http.MethodPost, billingPath, body), http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("a request that does not add up is refused", func(t *testing.T) {
		for name, body := range map[string]map[string]any{
			"no reason":           {"tenant_id": tenant, "status": "comped", "reason": ""},
			"a trial with no end": {"tenant_id": tenant, "status": "trial", "reason": "Ticket"},
			"comped with an end":  {"tenant_id": tenant, "status": "comped", "trial_ends_at": later, "reason": "Ticket"},
		} {
			rec := call(t, api, admin, http.MethodPost, billingPath, body)
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s: status = %d (%s), want 400 or 422", name, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("an unknown workspace is not found", func(t *testing.T) {
		body := map[string]any{"tenant_id": uuid.New(), "status": "comped", "reason": "Ticket 1042"}
		requireError(t, call(t, api, admin, http.MethodPost, billingPath, body), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("it extends a trial, and the owners can see who did and why", func(t *testing.T) {
		setBilling(t, api, admin, tenant, "trial", &later)
		if b := getTenant(t, api, owner, tenant).Billing; b.TrialEndsAt == nil || !b.TrialEndsAt.Equal(later) {
			t.Errorf("billing = %+v, want the trial to end at %v", b, later)
		}
		requireAudit(t, tenant, owner, "tenant.billing_changed by "+admin.id.String(), `"reason": "Ticket 1042"`)
		// It gave the administrator no access.
		requireStatus(t, call(t, api, admin, http.MethodGet, tenantPath(tenant), nil), http.StatusNotFound)
	})
}

func TestScheduledMailingInAReadOnlyWorkspace(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	owner, admin := tm.people["owner"], tm.people["admin"]
	tenant := tm.tenant.Id
	startMailWorker(t)
	putMailSettings(t, api, admin, tenant)
	addPerson(t, api, admin, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	draft := createMailing(t, api, admin, tenant, map[string]any{"name": "News", "require_opt_in": false, "en": map[string]any{"subject": "News", "body": "Body"}})
	m := scheduleMailing(t, api, admin, tenant, draft.Id, time.Now().Add(time.Hour))

	ended := time.Now().Add(-time.Minute)
	setBilling(t, api, owner, tenant, "trial", &ended)
	runScheduled(t, tenant, m)
	got := getMailing(t, api, admin, tenant, m.Id)
	if got.Status != oapi.MailingStatusDraft || got.ScheduleFailure == nil || *got.ScheduleFailure != oapi.MailingScheduleFailureReadOnly {
		t.Errorf("mailing = %+v, want a draft that failed with read_only", got)
	}
}

func TestTrialNotices(t *testing.T) {
	api := newAPIWith(t, auth.Options{}, tenants.Options{Trials: true})
	ownerEmail := uniqueEmail("owner")
	owner := makePlatformAdmin(t, newNamedPerson(t, api, "Example Owner", ownerEmail))
	tenant := createTenantOfKind(t, api, owner, "Example Business", oapi.TenantKindBusiness)
	staffEmail := uniqueEmail("staff")
	staff := newNamedPerson(t, api, "Example Staff", staffEmail)
	addMember(t, tenant.Id, owner, staff, "staff", "active")
	end := *tenant.Billing.TrialEndsAt

	box := &outbox{}
	run := func(at time.Time) {
		t.Helper()
		w := &messaging.TrialScanWorker{DB: db.App, Mailer: box.mailer(), Now: func() time.Time { return at }}
		if err := w.Work(t.Context(), &river.Job[messaging.TrialScanArgs]{}); err != nil {
			t.Fatal(err)
		}
	}
	subjects := func() []string {
		var out []string
		for _, e := range box.to(ownerEmail) {
			out = append(out, strings.Split(e.Subject, " · ")[0])
		}
		return out
	}

	run(end.Add(-10 * 24 * time.Hour)) // nothing yet
	// The provider cannot take it: the notice waits for the next run.
	down := &messaging.TrialScanWorker{DB: db.App, Mailer: (&outbox{}).mailer(), Now: func() time.Time { return end.Add(-6*24*time.Hour - time.Hour) }}
	down.Mailer.Sender = refusingSender{}
	if err := down.Work(t.Context(), &river.Job[messaging.TrialScanArgs]{}); err == nil {
		t.Error("a notice that did not go was not reported")
	}
	run(end.Add(-6 * 24 * time.Hour))
	run(end.Add(-5 * 24 * time.Hour)) // already told
	run(end.Add(-time.Hour))
	run(end.Add(time.Hour))
	run(end.Add(2 * time.Hour))
	want := []string{"Your Writ trial ends in 7 days", "Your Writ trial ends in 2 days", "Your Writ trial has ended"}
	if got := subjects(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the owner got %q, want %q", got, want)
	}
	if n := len(box.to(staffEmail)); n != 0 {
		t.Errorf("staff got %d notices, want none", n)
	}

	// A new end is a new trial, with its own notices.
	later := end.Add(30 * 24 * time.Hour)
	setBilling(t, api, owner, tenant.Id, "trial", &later)
	run(later.Add(time.Minute))
	if got := subjects(); len(got) != 4 || got[3] != "Your Writ trial has ended" {
		t.Errorf("after a new trial, the owner got %q", got)
	}
}

// refusingSender is a provider that is down.
type refusingSender struct{}

func (refusingSender) Send(context.Context, messaging.Email) (string, error) {
	return "", errors.New("the provider is down")
}
