package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// testBilling stands in for Stripe Billing on Writ's own account
// (decision 0065); testBillingSecret signs the events tests send to its
// webhook, which has its own secret.
var testBilling *billing.StandIn

var testBillingPrices = billing.Prices{billing.Monthly: "price_testmonthly", billing.Yearly: "price_testyearly"}

const testBillingSecret = "whsec_test000000000000billing"

func subscriptionPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/billing"
}

// billingEventAt sends an event to the billing webhook, signed with sign.
func billingEventAt(t *testing.T, api http.Handler, event map[string]any, sign func([]byte) string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/stripe-billing", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-tenants")
	if sign != nil {
		req.Header.Set("Stripe-Signature", sign(body))
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

// subscriptionEvent is an event about a subscription, made at created.
func subscriptionEvent(kind, customer, subscription, status string, created time.Time) map[string]any {
	return map[string]any{
		"id": "evt_" + strings.ReplaceAll(uuid.NewString(), "-", ""), "type": kind, "created": created.Unix(),
		"data": map[string]any{"object": map[string]any{
			"id": subscription, "object": "subscription", "customer": customer, "status": status, "cancel_at_period_end": false,
			"items": map[string]any{"data": []any{map[string]any{
				"price": map[string]any{"id": "price_testmonthly"}, "current_period_end": created.Add(30 * 24 * time.Hour).Unix(),
			}}},
		}},
	}
}

// sendBillingEvent sends a signed event and waits until it is worked.
func sendBillingEvent(t *testing.T, api http.Handler, tenantID uuid.UUID, event map[string]any) {
	t.Helper()
	rec := billingEventAt(t, api, event, func(b []byte) string { return stripehook.Sign(b, testBillingSecret, time.Now()) })
	requireStatus(t, rec, http.StatusOK)
	deadline := time.Now().Add(15 * time.Second)
	for {
		var waiting int
		if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM billing_events WHERE tenant_id = $1 AND processed_at IS NULL",
			tenantID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the billing event was not worked")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func getSubscription(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.BillingAccount {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, subscriptionPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.BillingAccount](t, rec)
}

func customerOf(t *testing.T, tenantID uuid.UUID) string {
	t.Helper()
	var id string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT provider_customer_id FROM billing_customers WHERE tenant_id = $1", tenantID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSubscribeToWrit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	admin := newPlatformAdmin(t, api)
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	owner, adminMember, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	trialEnd := time.Now().Add(10 * 24 * time.Hour)
	setBilling(t, api, admin, tenant, "trial", &trialEnd)

	// Owners only.
	for _, p := range []person{adminMember, staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, subscriptionPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}),
			http.StatusForbidden, apierror.PermissionDenied)
	}
	a := getSubscription(t, api, owner, tenant)
	if a.Billing.Status != oapi.BillingStatusTrial || a.Subscription != nil || a.Customer || !a.CanSubscribe ||
		len(a.Plans) != 2 || a.Plans[0] != oapi.BillingPlanMonthly || a.Plans[1] != oapi.BillingPlanYearly {
		t.Errorf("before subscribing: %+v", a)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/portal", map[string]any{"locale": "en"}),
		http.StatusConflict, apierror.NoBillingCustomer)

	// Subscribing makes the customer and sends the owner to Checkout,
	// which (the stand-in) sends them straight back.
	rec := call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "fr"})
	requireStatus(t, rec, http.StatusOK)
	if link := decode[oapi.BillingLink](t, rec); link.Url != "https://app.example.test/fr/app/settings/billing?stripe=done" {
		t.Errorf("checkout link = %s", link.Url)
	}
	customer := customerOf(t, tenant)
	var audited int
	if err := db.Superuser.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'billing.checkout_started'
		AND actor_user_id = $2 AND metadata->>'plan' = 'monthly'`, tenant, owner.id).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("checkout audited %d times (%v)", audited, err)
	}
	// Until Stripe says so, nothing changes; a second checkout reuses the
	// customer.
	requireStatus(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "yearly", "locale": "en"}), http.StatusOK)
	if again := customerOf(t, tenant); again != customer {
		t.Errorf("a second customer %s", again)
	}
	if err := db.Superuser.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'billing.customer_created'
		AND actor_user_id = $2 AND NOT metadata ? 'email'`, tenant, owner.id).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("the customer audited %d times (%v)", audited, err)
	}
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusTrial {
		t.Errorf("billing = %+v before Stripe's event", b)
	}

	// Stripe starts the subscription, in a trial until the workspace's
	// own trial ends.
	created := time.Now()
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.created", customer, "sub_e2e1", "trialing", created))
	b := getTenant(t, api, staff, tenant).Billing
	if b.Status != oapi.BillingStatusActive || b.TrialEndsAt != nil || b.GraceEndsAt != nil || b.ReadOnly {
		t.Errorf("subscribed: billing = %+v", b)
	}
	a = getSubscription(t, api, owner, tenant)
	if a.Subscription == nil || a.Subscription.Status != oapi.BillingSubscriptionStatusActive || a.Subscription.Plan == nil ||
		*a.Subscription.Plan != oapi.BillingPlanMonthly || a.Subscription.CurrentPeriodEnd == nil || !a.Customer || a.CanSubscribe {
		t.Errorf("subscribed: %+v", a.Subscription)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "yearly", "locale": "en"}),
		http.StatusConflict, apierror.AlreadySubscribed)
	rec = call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/portal", map[string]any{"locale": "en"})
	requireStatus(t, rec, http.StatusOK)
	if link := decode[oapi.BillingLink](t, rec); link.Url != "https://app.example.test/en/app/settings/billing?stripe=portal" {
		t.Errorf("portal link = %s", link.Url)
	}

	// A payment fails: the workspace keeps working for the grace period.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_e2e1", "past_due", created.Add(time.Second)))
	b = getTenant(t, api, staff, tenant).Billing
	if b.Status != oapi.BillingStatusPastDue || b.ReadOnly || b.GraceEndsAt == nil ||
		b.GraceEndsAt.Before(time.Now().Add(13*24*time.Hour)) || b.GraceEndsAt.After(time.Now().Add(14*24*time.Hour)) {
		t.Errorf("past due: billing = %+v, want 14 days' grace", b)
	}
	// An event older than the last changes nothing.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_e2e1", "active", created))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusPastDue {
		t.Errorf("an older event changed billing to %+v", b)
	}

	// Once the grace is up the workspace is read-only, but its owner can
	// still pay.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET grace_ends_at = now() - interval '1 minute' WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	if b := getTenant(t, api, staff, tenant).Billing; !b.ReadOnly {
		t.Errorf("after the grace: billing = %+v", b)
	}
	requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant), map[string]any{"first_name": "Robin"}),
		http.StatusForbidden, apierror.WorkspaceReadOnly)
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}),
		http.StatusConflict, apierror.AlreadySubscribed)
	requireStatus(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/portal", map[string]any{"locale": "en"}), http.StatusOK)

	// Paid at last.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_e2e1", "active", created.Add(2*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly || b.GraceEndsAt != nil {
		t.Errorf("paid: billing = %+v", b)
	}

	// Cancelled before the workspace's trial was over: the rest of the
	// trial is still the workspace's.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.deleted", customer, "sub_e2e1", "canceled", created.Add(3*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusTrial || b.ReadOnly ||
		b.TrialEndsAt == nil || b.TrialEndsAt.Sub(trialEnd).Abs() > time.Second {
		t.Errorf("cancelled in the trial: billing = %+v", b)
	}
	// Stripe never starts a cancelled subscription again.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_e2e1", "active", created.Add(4*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusTrial {
		t.Errorf("a cancelled subscription came back: %+v", b)
	}
	requireStatus(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "yearly", "locale": "en"}), http.StatusOK)
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.created", customer, "sub_e2e2", "active", created.Add(5*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly || b.TrialEndsAt != nil {
		t.Errorf("subscribed again: billing = %+v", b)
	}

	// Cancelled after the trial: read-only, and a new subscription may
	// start.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET trial_ends_at = now() - interval '1 day' WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.deleted", customer, "sub_e2e2", "canceled", created.Add(6*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusEnded || !b.ReadOnly {
		t.Errorf("cancelled: billing = %+v", b)
	}
	requireStatus(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "yearly", "locale": "en"}), http.StatusOK)
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.created", customer, "sub_e2e3", "active", created.Add(7*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly {
		t.Errorf("subscribed again: billing = %+v", b)
	}

	// Paused, nothing is paid, but Stripe can resume it: no second
	// subscription starts meanwhile.
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.paused", customer, "sub_e2e3", "paused", created.Add(8*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusEnded || !b.ReadOnly {
		t.Errorf("paused: billing = %+v", b)
	}
	if a := getSubscription(t, api, owner, tenant); a.CanSubscribe {
		t.Error("paused: an owner may subscribe again")
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}),
		http.StatusConflict, apierror.AlreadySubscribed)
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.resumed", customer, "sub_e2e3", "active", created.Add(9*time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly {
		t.Errorf("resumed: billing = %+v", b)
	}

	// Each change Stripe made is in the workspace's log, as Writ's.
	var changes []string
	rows, err := db.Superuser.Query(t.Context(), `SELECT metadata->>'status' FROM audit_log
		WHERE tenant_id = $1 AND action = 'billing.status_changed' AND actor_user_id IS NULL ORDER BY created_at, id`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		changes = append(changes, s)
	}
	if strings.Join(changes, ",") != "active,past_due,active,trial,active,ended,active,ended,active" {
		t.Errorf("status changes logged: %v", changes)
	}
}

func TestBillingWebhook(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	admin := newPlatformAdmin(t, api)
	tm := newTeamOfKind(t, api, "Example Business", oapi.TenantKindBusiness)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	trialEnd := time.Now().Add(time.Hour)
	setBilling(t, api, admin, tenant, "trial", &trialEnd)
	requireStatus(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}), http.StatusOK)
	customer := customerOf(t, tenant)
	sign := func(b []byte) string { return stripehook.Sign(b, testBillingSecret, time.Now()) }

	// Only Stripe, with this endpoint's own secret, recently.
	event := subscriptionEvent("customer.subscription.created", customer, "sub_hook1", "active", time.Now())
	requireError(t, billingEventAt(t, api, event, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingEventAt(t, api, event, func(b []byte) string { return stripehook.Sign(b, testStripeSecret, time.Now()) }),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingEventAt(t, api, event, func(b []byte) string { return stripehook.Sign(b, testBillingSecret, time.Now().Add(-time.Hour)) }),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingEventAt(t, api, map[string]any{"id": "nope"}, sign), http.StatusBadRequest, apierror.BadRequest)

	// Ignored: kinds Writ does not use, customers no workspace has, and
	// events from connected accounts (the payments module's).
	other := subscriptionEvent("invoice.paid", customer, "sub_hook1", "active", time.Now())
	requireStatus(t, billingEventAt(t, api, other, sign), http.StatusOK)
	stranger := subscriptionEvent("customer.subscription.created", "cus_nobody", "sub_hook9", "active", time.Now())
	requireStatus(t, billingEventAt(t, api, stranger, sign), http.StatusOK)
	connected := subscriptionEvent("customer.subscription.created", customer, "sub_hook8", "active", time.Now())
	connected["account"] = "acct_somebody"
	requireStatus(t, billingEventAt(t, api, connected, sign), http.StatusOK)
	var kept int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM billing_events WHERE tenant_id = $1", tenant).Scan(&kept); err != nil || kept != 0 {
		t.Errorf("%d ignored events kept (%v)", kept, err)
	}

	// An event sent twice is kept once.
	sendBillingEvent(t, api, tenant, event)
	sendBillingEvent(t, api, tenant, event)
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM billing_events WHERE tenant_id = $1", tenant).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("%d events kept (%v)", kept, err)
	}
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive {
		t.Errorf("billing = %+v", b)
	}

	// Stripe's times are whole seconds: of two events in one second, the
	// one further along wins, whichever came last.
	sameSecond := time.Unix(time.Now().Unix()+1, 0)
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_hook1", "past_due", sameSecond))
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.updated", customer, "sub_hook1", "incomplete", sameSecond))
	var status string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT status FROM billing_subscriptions WHERE provider_subscription_id = 'sub_hook1'").Scan(&status); err != nil || status != "past_due" {
		t.Errorf("after a pending event in the same second: %s (%v)", status, err)
	}

	// Stripe never changes a comped workspace.
	setBilling(t, api, admin, tenant, "comped", nil)
	sendBillingEvent(t, api, tenant, subscriptionEvent("customer.subscription.deleted", customer, "sub_hook1", "canceled", time.Now().Add(time.Second)))
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusComped || b.ReadOnly {
		t.Errorf("comped workspace: billing = %+v", b)
	}
	// And a comped workspace has nothing to pay.
	if a := getSubscription(t, api, owner, tenant); a.CanSubscribe {
		t.Error("comped: an owner may subscribe")
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}),
		http.StatusConflict, apierror.BillingNotNeeded)

	// Another workspace's owner cannot reach this one's billing.
	outsider := newTeam(t, api).people["owner"]
	requireError(t, call(t, api, outsider, http.MethodGet, subscriptionPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
}
