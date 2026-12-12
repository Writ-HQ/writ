package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Self-service safeguards (decision 0067).

func currentUser(t *testing.T, api http.Handler, p person) oapi.CurrentUser {
	t.Helper()
	rec := call(t, api, p, http.MethodGet, "/v1/me", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.CurrentUser](t, rec)
}

func TestSelfServiceLimits(t *testing.T) {
	api := newAPIWith(t, auth.Options{}, tenants.Options{SelfServe: true, Trials: true})
	selfServe := []oapi.TenantKind{oapi.TenantKindOffice, oapi.TenantKindAdvocacy, oapi.TenantKindCharity, oapi.TenantKindBusiness}

	t.Run("needs a verified email", func(t *testing.T) {
		unverified := newPerson(t, api)
		me := currentUser(t, api, unverified)
		if me.CanCreateWorkspace || !slices.Equal(me.WorkspaceKinds, selfServe) {
			t.Errorf("me = %v %v, want not allowed, with the kinds it could make", me.CanCreateWorkspace, me.WorkspaceKinds)
		}
		rec := call(t, api, unverified, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Group", "kind": "advocacy"})
		requireError(t, rec, http.StatusForbidden, apierror.EmailNotVerified)
	})

	anyone := newPersonWithEmail(t, api, "sam.example@example.test")

	me := currentUser(t, api, anyone)
	if !me.CanCreateWorkspace || !slices.Equal(me.WorkspaceKinds, selfServe) {
		t.Errorf("me = %v %v, want allowed, every kind but campaign", me.CanCreateWorkspace, me.WorkspaceKinds)
	}

	t.Run("no campaign through self-service", func(t *testing.T) {
		rec := call(t, api, anyone, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Campaign", "kind": "campaign"})
		requireError(t, rec, http.StatusForbidden, apierror.PermissionDenied)
		rec = call(t, api, anyone, http.MethodPost, "/v1/workspace-setup/preview", map[string]any{"kind": "campaign", "goals": []string{}, "languages": []string{"en"}})
		requireError(t, rec, http.StatusForbidden, apierror.PermissionDenied)
	})

	first := createTenantOfKind(t, api, anyone, "Example Advocacy Group", oapi.TenantKindAdvocacy)
	second := createTenantOfKind(t, api, anyone, "Example Business", oapi.TenantKindBusiness)
	t.Run("only a person's first workspace gets a trial", func(t *testing.T) {
		if first.Billing.Status != oapi.BillingStatusTrial {
			t.Errorf("first workspace's billing = %s, want trial", first.Billing.Status)
		}
		// A later one is never comped: its trial is already over, so it is
		// read-only until paid for.
		if second.Billing.Status != oapi.BillingStatusTrial || !second.Billing.ReadOnly {
			t.Errorf("second workspace's billing = %+v, want a trial already ended", second.Billing)
		}
		rec := call(t, api, anyone, http.MethodPost, "/v1/tenants/"+second.Id.String()+"/tags", map[string]any{"name": "Example"})
		requireError(t, rec, http.StatusForbidden, apierror.WorkspaceReadOnly)
	})

	createTenantOfKind(t, api, anyone, "Example Charity", oapi.TenantKindCharity)
	t.Run("at most three a day", func(t *testing.T) {
		rec := call(t, api, anyone, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Office", "kind": "office"})
		requireError(t, rec, http.StatusTooManyRequests, apierror.WorkspaceLimit)
		if got := rec.Header().Get("Retry-After"); got != "86400" {
			t.Errorf("Retry-After = %q, want a day", got)
		}
		if me := currentUser(t, api, anyone); me.CanCreateWorkspace {
			t.Error("me says the person may create a fourth workspace today")
		}
	})

	t.Run("platform administrators have no limits", func(t *testing.T) {
		admin := newPlatformAdmin(t, api)
		if me := currentUser(t, api, admin); !me.CanCreateWorkspace || !slices.Contains(me.WorkspaceKinds, oapi.TenantKindCampaign) {
			t.Errorf("me = %v %v, want allowed, campaigns too", me.CanCreateWorkspace, me.WorkspaceKinds)
		}
		for i := range 4 {
			tenant := createTenant(t, api, admin, "Example Campaign "+string(rune('A'+i)))
			if tenant.Billing.Status != oapi.BillingStatusComped {
				t.Errorf("a campaign's billing = %s, want comped", tenant.Billing.Status)
			}
		}
		if tenant := createTenantOfKind(t, api, admin, "Example Business", oapi.TenantKindBusiness); tenant.Billing.Status != oapi.BillingStatusTrial {
			t.Errorf("an administrator's new business = %s, want a trial", tenant.Billing.Status)
		}
	})

	t.Run("without self-service, others may create none", func(t *testing.T) {
		closed := newAPI(t, auth.Options{})
		if me := currentUser(t, closed, newPerson(t, closed)); me.CanCreateWorkspace || len(me.WorkspaceKinds) != 0 {
			t.Errorf("me = %v %v, want neither", me.CanCreateWorkspace, me.WorkspaceKinds)
		}
	})
}

const reviewsPath = "/v1/admin/mailing-reviews"

func listReviews(t *testing.T, api http.Handler, as person) []oapi.MailingReview {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, reviewsPath, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.MailingReviewList](t, rec).Data
}

func TestTrialMailings(t *testing.T) {
	api := newAPIWith(t, auth.Options{}, tenants.Options{SelfServe: true, Trials: true})
	ownerEmail := uniqueEmail("owner")
	owner := newNamedPerson(t, api, "Example Owner", ownerEmail)
	tenant := createTenantOfKind(t, api, owner, "Example Advocacy Group", oapi.TenantKindAdvocacy).Id
	reviewer := newPlatformAdmin(t, api)
	box := startMailWorker(t)
	putMailSettings(t, api, owner, tenant)
	addReaders(t, tenant, owner, messaging.ReviewThreshold+1)
	news := map[string]any{"name": "News", "require_opt_in": false, "en": map[string]any{"subject": "Our news", "body": "Fictional news."}}
	draft := createMailing(t, api, owner, tenant, news)

	held := sendMailing(t, api, owner, tenant, draft.Id)
	t.Run("a first large mailing waits for review", func(t *testing.T) {
		if held.Status != oapi.MailingStatusInReview || held.ReviewRequestedAt == nil || held.RecipientCount == nil || *held.RecipientCount != messaging.ReviewThreshold+1 {
			t.Errorf("mailing = %s, requested %v, count %v; want in review for %d", held.Status, held.ReviewRequestedAt, held.RecipientCount, messaging.ReviewThreshold+1)
		}
		requireAudit(t, tenant, owner, "mailing.review_requested", "")
	})

	t.Run("only platform administrators see what waits", func(t *testing.T) {
		requireError(t, call(t, api, owner, http.MethodGet, reviewsPath, nil), http.StatusForbidden, apierror.PermissionDenied)
		var found *oapi.MailingReview
		for _, r := range listReviews(t, api, reviewer) {
			if r.MailingId == draft.Id {
				found = &r
			}
		}
		if found == nil || found.TenantId != tenant || found.En == nil || found.En.Subject != "Our news" || found.Fr != nil || found.RecipientCount != messaging.ReviewThreshold+1 {
			t.Fatalf("review = %+v, want this mailing with its English text and audience", found)
		}
		body := map[string]any{"tenant_id": tenant, "mailing_id": draft.Id}
		requireError(t, call(t, api, owner, http.MethodPost, reviewsPath+"/approve", body), http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("refusing needs a note, returns it to draft and tells the sender", func(t *testing.T) {
		body := map[string]any{"tenant_id": tenant, "mailing_id": draft.Id}
		requireBadField(t, call(t, api, reviewer, http.MethodPost, reviewsPath+"/refuse", body), "note")
		body["note"] = "Please add your postal address to the text."
		requireStatus(t, call(t, api, reviewer, http.MethodPost, reviewsPath+"/refuse", body), http.StatusNoContent)
		got := getMailing(t, api, owner, tenant, draft.Id)
		if got.Status != oapi.MailingStatusDraft || got.ReviewRefusal == nil || *got.ReviewRefusal != body["note"] {
			t.Errorf("mailing = %s with %v, want a draft with the note", got.Status, got.ReviewRefusal)
		}
		requireAudit(t, tenant, owner, "mailing.review_refused by "+reviewer.id.String(), "")
		if a, ok := findActivity(t, api, reviewer, "mailing.review_refused"); !ok || a.TargetId == nil || *a.TargetId != draft.Id || a.Workspace == nil || a.Workspace.Id != tenant {
			t.Errorf("admin log = %+v, %v; want the refusal", a, ok)
		}
		waitFor(t, "the refusal notice", func() bool { return len(box.to(ownerEmail)) == 1 })
		if e := box.to(ownerEmail)[0]; !strings.HasPrefix(e.Subject, "Your mailing was not sent") || !strings.Contains(e.Text, "postal address") {
			t.Errorf("notice = %q, want the refusal with its note", e.Subject)
		}
		requireStatus(t, call(t, api, reviewer, http.MethodPost, reviewsPath+"/refuse", body), http.StatusNotFound)
	})

	t.Run("the team can take it back from review", func(t *testing.T) {
		sendMailing(t, api, owner, tenant, draft.Id)
		rec := call(t, api, owner, http.MethodPost, mailingPath(tenant, draft.Id)+"/unschedule", nil)
		requireStatus(t, rec, http.StatusOK)
		if got := decode[oapi.Mailing](t, rec); got.Status != oapi.MailingStatusDraft || got.ReviewRequestedAt != nil {
			t.Errorf("mailing = %s, want a draft", got.Status)
		}
		requireAudit(t, tenant, owner, "mailing.review_withdrawn", "")
	})

	t.Run("approving sends it, at most 200 a day during the trial", func(t *testing.T) {
		sendMailing(t, api, owner, tenant, draft.Id)
		// The mailing is only found in its own workspace.
		other := createTenantOfKind(t, api, reviewer, "Example Charity", oapi.TenantKindCharity).Id
		wrong := map[string]any{"tenant_id": other, "mailing_id": draft.Id}
		requireStatus(t, call(t, api, reviewer, http.MethodPost, reviewsPath+"/approve", wrong), http.StatusNotFound)
		body := map[string]any{"tenant_id": tenant, "mailing_id": draft.Id}
		requireStatus(t, call(t, api, reviewer, http.MethodPost, reviewsPath+"/approve", body), http.StatusNoContent)
		requireAudit(t, tenant, owner, "mailing.review_approved by "+reviewer.id.String(), "")
		if a, ok := findActivity(t, api, reviewer, "mailing.review_approved"); !ok || a.TargetId == nil || *a.TargetId != draft.Id {
			t.Errorf("admin log = %+v, %v; want the approval", a, ok)
		}
		waitFor(t, "the day's limit", func() bool {
			m := getMailing(t, api, owner, tenant, draft.Id)
			return m.HeldUntil != nil
		})
		got := getMailing(t, api, owner, tenant, draft.Id)
		if got.Status != oapi.MailingStatusSending || got.Stats == nil || got.Stats.Sent != messaging.DailyTrialLimit {
			t.Errorf("mailing = %s, stats %+v; want sending, %d sent today", got.Status, got.Stats, messaging.DailyTrialLimit)
		}
		if got.HeldUntil.Before(time.Now()) || got.HeldUntil.After(time.Now().Add(25*time.Hour)) {
			t.Errorf("held until %v, want the start of tomorrow", got.HeldUntil)
		}
		waitFor(t, "the approval notice", func() bool { return len(box.to(ownerEmail)) == 2 })
		if e := box.to(ownerEmail)[1]; !strings.HasPrefix(e.Subject, "Your mailing was approved") {
			t.Errorf("notice = %q, want the approval", e.Subject)
		}
	})

	t.Run("after one approval, large mailings do not wait", func(t *testing.T) {
		next := createMailing(t, api, owner, tenant, news)
		if got := sendMailing(t, api, owner, tenant, next.Id); got.Status != oapi.MailingStatusSending {
			t.Errorf("mailing = %s, want sending", got.Status)
		}
	})
}
