package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// testBilling stands in for Helcim on Writ's own account (decision 0087);
// testBillingVerifier signs the notices tests send to its webhook.
var testBilling *billing.StandIn

var testBillingPlans = billing.Plans{billing.Monthly: "1001", billing.Yearly: "1002"}

const testBillingVerifier = "dGVzdFZlcmlmaWVyVG9rZW4wMDAwMDA=" //nolint:gosec // fictional

var helcimZone = func() *time.Location {
	loc, err := time.LoadLocation("America/Edmonton")
	if err != nil {
		panic(err)
	}
	return loc
}()

func subscriptionPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/billing"
}

func getSubscription(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.BillingAccount {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, subscriptionPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.BillingAccount](t, rec)
}

// startCheck starts a card check: to subscribe to plan, or with plan ""
// to change the card.
func startCheck(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, plan string) oapi.BillingCheckout {
	t.Helper()
	path, body := subscriptionPath(tenantID)+"/checkout", map[string]any{"plan": plan, "locale": "fr"}
	if plan == "" {
		path, body = subscriptionPath(tenantID)+"/card", map[string]any{"locale": "en"}
	}
	rec := call(t, api, as, http.MethodPost, path, body)
	requireStatus(t, rec, http.StatusOK)
	c := decode[oapi.BillingCheckout](t, rec)
	if !c.StandIn || c.CheckoutToken == "" || c.ExpiresAt.Before(time.Now().Add(50*time.Minute)) || c.ExpiresAt.After(time.Now().Add(time.Hour)) {
		t.Fatalf("card check = %+v", c)
	}
	return c
}

func finishCheck(t *testing.T, api http.Handler, as person, tenantID, checkoutID uuid.UUID, transactionID string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPost, subscriptionPath(tenantID)+"/checkouts/"+checkoutID.String()+"/finish",
		map[string]any{"transaction_id": transactionID})
}

// subscribe checks a card for the plan and finishes, as the web page does
// with the stand-in.
func subscribe(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, plan string) oapi.BillingAccount {
	t.Helper()
	c := startCheck(t, api, as, tenantID, plan)
	rec := finishCheck(t, api, as, tenantID, c.CheckoutId, c.CheckoutToken)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.BillingAccount](t, rec)
}

// syncBilling runs the hourly read-back of every subscription.
func syncBilling(t *testing.T) {
	t.Helper()
	w := &billing.SyncWorker{DB: db.App, Provider: testBilling, Plans: testBillingPlans}
	if err := w.Work(t.Context(), &river.Job[billing.SyncArgs]{}); err != nil {
		t.Fatal(err)
	}
}

// latestSubscription is the Helcim id of the workspace's latest
// subscription.
func latestSubscription(t *testing.T, tenantID uuid.UUID) string {
	t.Helper()
	var id string
	if err := db.Superuser.QueryRow(t.Context(), `SELECT provider_subscription_id FROM billing_subscriptions
		WHERE tenant_id = $1 ORDER BY state_at DESC, id LIMIT 1`, tenantID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func customerOf(t *testing.T, tenantID uuid.UUID) string {
	t.Helper()
	var id string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT provider_customer_id FROM billing_customers WHERE tenant_id = $1", tenantID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func audited(t *testing.T, tenantID uuid.UUID, action string, actor uuid.UUID, where string) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = $2
		AND actor_user_id = $3 AND `+where, tenantID, action, actor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func helcimDate(ts time.Time) string { return ts.In(helcimZone).Format(time.DateOnly) }

func TestSubscribeToWrit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	owner, adminMember, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	trialEnd := time.Now().Add(10 * 24 * time.Hour)
	setBilling(t, api, admin, tenant, "trial", &trialEnd)

	// Owners only.
	for _, p := range []person{adminMember, staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, subscriptionPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		for path, body := range map[string]any{
			"/checkout": map[string]any{"plan": "monthly", "locale": "en"}, "/card": map[string]any{"locale": "en"},
			"/plan": map[string]any{"plan": "yearly"}, "/cancel": nil,
		} {
			requireError(t, call(t, api, p, http.MethodPost, subscriptionPath(tenant)+path, body), http.StatusForbidden, apierror.PermissionDenied)
		}
	}
	a := getSubscription(t, api, owner, tenant)
	if a.Billing.Status != oapi.BillingStatusTrial || a.Subscription != nil || a.Card != nil || !a.CanSubscribe ||
		len(a.Plans) != 2 || a.Plans[0] != oapi.BillingPlanMonthly || a.Plans[1] != oapi.BillingPlanYearly {
		t.Errorf("before subscribing: %+v", a)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/card", map[string]any{"locale": "en"}),
		http.StatusConflict, apierror.NoBillingCustomer)
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/cancel", nil), http.StatusConflict, apierror.NotSubscribed)
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/plan", map[string]any{"plan": "yearly"}),
		http.StatusConflict, apierror.NotSubscribed)

	// Starting makes the customer, with the workspace's name only, and a
	// card check; nothing changes until it is finished.
	check := startCheck(t, api, owner, tenant, "monthly")
	customer := customerOf(t, tenant)
	if n := audited(t, tenant, "billing.checkout_started", owner.id, "metadata->>'plan' = 'monthly'"); n != 1 {
		t.Errorf("card check audited %d times", n)
	}
	second := startCheck(t, api, owner, tenant, "yearly")
	if again := customerOf(t, tenant); again != customer {
		t.Errorf("a second customer %s", again)
	}
	if n := audited(t, tenant, "billing.customer_created", owner.id, "NOT metadata ? 'name'"); n != 1 {
		t.Errorf("the customer audited %d times", n)
	}
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusTrial {
		t.Errorf("billing = %+v before the card check is finished", b)
	}

	// Only a transaction Helcim confirms for this workspace's customer
	// finishes it.
	requireError(t, finishCheck(t, api, owner, tenant, check.CheckoutId, "standin-nothing"), http.StatusConflict, apierror.CheckoutFailed)
	requireError(t, finishCheck(t, api, owner, tenant, uuid.New(), check.CheckoutToken), http.StatusNotFound, apierror.NotFound)
	other := newTeamOfKind(t, api, "Example Business", oapi.TenantKindBusiness)
	setBilling(t, api, admin, other.tenant.Id, "trial", &trialEnd)
	othersCheck := startCheck(t, api, other.people["owner"], other.tenant.Id, "monthly")
	requireError(t, finishCheck(t, api, owner, tenant, othersCheck.CheckoutId, check.CheckoutToken), http.StatusNotFound, apierror.NotFound)
	requireError(t, finishCheck(t, api, owner, tenant, check.CheckoutId, othersCheck.CheckoutToken), http.StatusConflict, apierror.CheckoutFailed)
	requireError(t, finishCheck(t, api, adminMember, tenant, check.CheckoutId, check.CheckoutToken), http.StatusForbidden, apierror.PermissionDenied)

	// Finished, the workspace is subscribed; the first charge waits for
	// the day after its trial ends.
	rec := finishCheck(t, api, owner, tenant, check.CheckoutId, check.CheckoutToken)
	requireStatus(t, rec, http.StatusOK)
	a = decode[oapi.BillingAccount](t, rec)
	if a.Subscription == nil || a.Subscription.Status != oapi.BillingSubscriptionStatusActive || a.Subscription.Plan == nil ||
		*a.Subscription.Plan != oapi.BillingPlanMonthly || a.Subscription.CurrentPeriodEnd == nil || a.Subscription.CancelAtPeriodEnd ||
		a.CanSubscribe || a.Card == nil || a.Card.Brand != "VI" || a.Card.Last4 != "9990" {
		t.Fatalf("subscribed: %+v", a)
	}
	if got, want := helcimDate(*a.Subscription.CurrentPeriodEnd), helcimDate(trialEnd.In(helcimZone).AddDate(0, 0, 1)); got != want {
		t.Errorf("first charge on %s, want %s", got, want)
	}
	b := getTenant(t, api, staff, tenant).Billing
	if b.Status != oapi.BillingStatusActive || b.TrialEndsAt != nil || b.ReadOnly {
		t.Errorf("subscribed: billing = %+v", b)
	}
	if n := audited(t, tenant, "billing.subscribed", owner.id, "metadata->>'plan' = 'monthly'"); n != 1 {
		t.Errorf("subscribing audited %d times", n)
	}
	// A card check finishes once, and one subscription at a time.
	requireError(t, finishCheck(t, api, owner, tenant, check.CheckoutId, check.CheckoutToken), http.StatusConflict, apierror.CheckoutFailed)
	requireError(t, finishCheck(t, api, owner, tenant, second.CheckoutId, second.CheckoutToken), http.StatusConflict, apierror.AlreadySubscribed)
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "yearly", "locale": "en"}),
		http.StatusConflict, apierror.AlreadySubscribed)

	// A payment fails: the hourly read-back makes it past due, with 14
	// days' grace.
	monthly := latestSubscription(t, tenant)
	if err := testBilling.SetSubscription(monthly, "active", "declined"); err != nil {
		t.Fatal(err)
	}
	syncBilling(t)
	b = getTenant(t, api, staff, tenant).Billing
	if b.Status != oapi.BillingStatusPastDue || b.ReadOnly || b.GraceEndsAt == nil ||
		b.GraceEndsAt.Before(time.Now().Add(13*24*time.Hour)) || b.GraceEndsAt.After(time.Now().Add(14*24*time.Hour)) {
		t.Errorf("past due: billing = %+v, want 14 days' grace", b)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/plan", map[string]any{"plan": "yearly"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Once the grace is up the workspace is read-only, but its owner can
	// still change the card, which tries the payment again.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET grace_ends_at = now() - interval '1 minute' WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	if b := getTenant(t, api, staff, tenant).Billing; !b.ReadOnly {
		t.Errorf("after the grace: billing = %+v", b)
	}
	requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant), map[string]any{"first_name": "Robin"}),
		http.StatusForbidden, apierror.WorkspaceReadOnly)
	card := startCheck(t, api, owner, tenant, "")
	requireStatus(t, finishCheck(t, api, owner, tenant, card.CheckoutId, card.CheckoutToken), http.StatusOK)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly || b.GraceEndsAt != nil {
		t.Errorf("paid on the new card: billing = %+v", b)
	}
	if n := audited(t, tenant, "billing.card_changed", owner.id, "true"); n != 1 {
		t.Errorf("the card change audited %d times", n)
	}

	// Switching plan ends the monthly subscription and starts a yearly
	// one from the next billing date.
	rec = call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/plan", map[string]any{"plan": "yearly"})
	requireStatus(t, rec, http.StatusOK)
	a = decode[oapi.BillingAccount](t, rec)
	if a.Subscription == nil || a.Subscription.Plan == nil || *a.Subscription.Plan != oapi.BillingPlanYearly ||
		a.Subscription.Status != oapi.BillingSubscriptionStatusActive || a.CanSubscribe {
		t.Errorf("switched: %+v", a.Subscription)
	}
	yearly := latestSubscription(t, tenant)
	if yearly == monthly {
		t.Fatal("no new subscription for the yearly plan")
	}
	if n := audited(t, tenant, "billing.plan_changed", owner.id, "metadata->>'plan' = 'yearly'"); n != 1 {
		t.Errorf("the switch audited %d times", n)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/plan", map[string]any{"plan": "yearly"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	syncBilling(t)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive {
		t.Errorf("after the switch and a read-back: billing = %+v", b)
	}

	// Cancelling keeps the workspace active for the time paid; meanwhile
	// the owner may subscribe again. Twice changes nothing.
	for range 2 {
		rec = call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/cancel", nil)
		requireStatus(t, rec, http.StatusOK)
		a = decode[oapi.BillingAccount](t, rec)
		if a.Subscription == nil || !a.Subscription.CancelAtPeriodEnd || a.Subscription.Status != oapi.BillingSubscriptionStatusActive || !a.CanSubscribe {
			t.Errorf("cancelled: %+v, can subscribe %v", a.Subscription, a.CanSubscribe)
		}
	}
	if n := audited(t, tenant, "billing.cancelled", owner.id, "true"); n != 1 {
		t.Errorf("cancelling audited %d times", n)
	}
	syncBilling(t)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive {
		t.Errorf("cancelled with time left, after a read-back: billing = %+v", b)
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/plan", map[string]any{"plan": "monthly"}),
		http.StatusConflict, apierror.NotSubscribed)

	// Once the paid time is up, and the trial long over, the read-back
	// ends it: read-only.
	if _, err := db.Superuser.Exec(t.Context(), `UPDATE billing_subscriptions SET current_period_end = now() - interval '1 minute'
		WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE tenants SET trial_ends_at = now() - interval '1 day' WHERE id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	syncBilling(t)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusEnded || !b.ReadOnly {
		t.Errorf("paid time up: billing = %+v", b)
	}

	// Read-only, the owner can subscribe again, charged from today.
	a = subscribe(t, api, owner, tenant, "monthly")
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly {
		t.Errorf("subscribed again: billing = %+v", b)
	}
	if a.Subscription == nil || helcimDate(*a.Subscription.CurrentPeriodEnd) != helcimDate(time.Now().In(helcimZone).AddDate(0, 1, 0)) {
		t.Errorf("subscribed again: %+v", a.Subscription)
	}

	// Paused in Helcim, nothing is paid, but it can be resumed: no
	// second subscription starts meanwhile.
	again := latestSubscription(t, tenant)
	if err := testBilling.SetSubscription(again, "paused", ""); err != nil {
		t.Fatal(err)
	}
	syncBilling(t)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusEnded || !b.ReadOnly {
		t.Errorf("paused: billing = %+v", b)
	}
	if a := getSubscription(t, api, owner, tenant); a.CanSubscribe {
		t.Error("paused: an owner may subscribe again")
	}
	requireError(t, call(t, api, owner, http.MethodPost, subscriptionPath(tenant)+"/checkout", map[string]any{"plan": "monthly", "locale": "en"}),
		http.StatusConflict, apierror.AlreadySubscribed)
	if err := testBilling.SetSubscription(again, "active", ""); err != nil {
		t.Fatal(err)
	}
	syncBilling(t)
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusActive || b.ReadOnly {
		t.Errorf("resumed: billing = %+v", b)
	}

	// Each change the read-back or subscribing made is in the
	// workspace's log, as Writ's.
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
	if strings.Join(changes, ",") != "active,past_due,active,ended,active,ended,active" {
		t.Errorf("status changes logged: %v", changes)
	}
}

// billingNotice sends a notice to the billing webhook, signed with sign.
func billingNotice(t *testing.T, api http.Handler, notice map[string]any, sign func(id, ts string, body []byte) string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(notice)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/billing", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-tenants")
	id, ts := "msg_"+strings.ReplaceAll(uuid.NewString(), "-", ""), strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", ts)
	if sign != nil {
		req.Header.Set("webhook-signature", sign(id, ts, body))
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func queuedChecks(t *testing.T, transactionID string) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM river.river_job WHERE kind = 'billing.transaction' AND args->>'transaction_id' = $1",
		transactionID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBillingWebhook(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	tm := newTeamOfKind(t, api, "Example Business", oapi.TenantKindBusiness)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	trialEnd := time.Now().Add(time.Hour)
	setBilling(t, api, admin, tenant, "trial", &trialEnd)
	subscribe(t, api, owner, tenant, "monthly")
	sign := func(id, ts string, body []byte) string { return billing.SignWebhook(testBillingVerifier, id, ts, body) }

	// Only Helcim, with the verifier token, recently.
	notice := map[string]any{"id": "25764674", "type": "cardTransaction"}
	requireError(t, billingNotice(t, api, notice, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingNotice(t, api, notice, func(id, ts string, body []byte) string {
		return billing.SignWebhook("b3RoZXJWZXJpZmllclRva2VuMDAwMA==", id, ts, body)
	}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingNotice(t, api, notice, func(id, _ string, body []byte) string {
		old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
		return billing.SignWebhook(testBillingVerifier, id, old, body)
	}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, billingNotice(t, api, map[string]any{"id": "1"}, sign), http.StatusBadRequest, apierror.BadRequest)

	// Other notices, and ids that are not Helcim's, queue nothing.
	requireStatus(t, billingNotice(t, api, map[string]any{"type": "terminalCancel", "data": map[string]any{}}, sign), http.StatusOK)
	requireStatus(t, billingNotice(t, api, map[string]any{"id": "../x", "type": "cardTransaction"}, sign), http.StatusOK)
	if n := queuedChecks(t, "../x"); n != 0 {
		t.Errorf("%d checks queued for a bad id", n)
	}
	// A card transaction queues one check, however often Helcim sends it.
	requireStatus(t, billingNotice(t, api, notice, sign), http.StatusOK)
	requireStatus(t, billingNotice(t, api, notice, sign), http.StatusOK)
	if n := queuedChecks(t, "25764674"); n != 1 {
		t.Errorf("%d checks queued", n)
	}

	// The check reads that customer's subscriptions back.
	if err := testBilling.SetSubscription(latestSubscription(t, tenant), "active", "failed"); err != nil {
		t.Fatal(err)
	}
	token, err := testBilling.StartCheck(t.Context(), customerOf(t, tenant), "en")
	if err != nil {
		t.Fatal(err)
	}
	w := &billing.TransactionWorker{DB: db.App, Provider: testBilling, Plans: testBillingPlans}
	if err := w.Work(t.Context(), &river.Job[billing.TransactionArgs]{Args: billing.TransactionArgs{TransactionID: token}}); err != nil {
		t.Fatal(err)
	}
	if b := getTenant(t, api, staff, tenant).Billing; b.Status != oapi.BillingStatusPastDue {
		t.Errorf("after a failed renewal: billing = %+v", b)
	}
	// A transaction Helcim does not know changes nothing.
	if err := w.Work(t.Context(), &river.Job[billing.TransactionArgs]{Args: billing.TransactionArgs{TransactionID: "standin-unknown"}}); err != nil {
		t.Errorf("an unknown transaction: %v", err)
	}

	// Helcim never changes a comped workspace.
	setBilling(t, api, admin, tenant, "comped", nil)
	if err := testBilling.SetSubscription(latestSubscription(t, tenant), "cancelled", ""); err != nil {
		t.Fatal(err)
	}
	syncBilling(t)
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
	requireError(t, call(t, api, outsider, http.MethodPost, subscriptionPath(tenant)+"/cancel", nil), http.StatusNotFound, apierror.NotFound)
}
