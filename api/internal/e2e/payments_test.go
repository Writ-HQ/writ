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
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// testPayments stands in for Stripe (decision 0057); testStripeSecret
// signs the events tests send as Stripe would.
var testPayments *payments.StandIn

const testStripeSecret = "whsec_test0000000000000000e2e"

func paymentAccountPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/payment-account"
}

func paymentsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/payments"
}

// stripeEvent sends an event to the webhook, signed at the given time.
func stripeEventAt(t *testing.T, api http.Handler, event map[string]any, signature func([]byte) string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/stripe", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-tenants")
	if signature != nil {
		req.Header.Set("Stripe-Signature", signature(body))
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func stripeEvent(t *testing.T, api http.Handler, event map[string]any) {
	t.Helper()
	rec := stripeEventAt(t, api, event, func(b []byte) string { return stripehook.Sign(b, testStripeSecret, time.Now()) })
	requireStatus(t, rec, http.StatusOK)
}

func newEvent(account, kind string, object map[string]any) map[string]any {
	return map[string]any{"id": "evt_" + strings.ReplaceAll(uuid.NewString(), "-", ""), "type": kind, "account": account,
		"created": time.Now().Unix(), "data": map[string]any{"object": object}}
}

func getPayment(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Payment {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, paymentsPath(tenantID)+"/"+id.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Payment](t, rec)
}

// waitForPayment reads a payment until done says it has changed.
func waitForPayment(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID, done func(oapi.Payment) bool) oapi.Payment {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		p := getPayment(t, api, as, tenantID, id)
		if done(p) {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("payment %s did not change: %+v", id, p)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func listPayments(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []oapi.Payment {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, paymentsPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PaymentPage](t, rec).Data
}

// checkoutOf reads what the stand-in made for a payment, as Stripe knows
// it: its session.
func checkoutOf(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var session string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT checkout_session_id FROM payments WHERE id = $1", id).Scan(&session); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestPayments(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)

	// An office takes no payments: its operations are not there at all.
	office := newTeam(t, api)
	requireError(t, call(t, api, office.people["owner"], http.MethodGet, paymentAccountPath(office.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, office.people["owner"], http.MethodPost, paymentsPath(office.tenant.Id),
		map[string]any{"amount_cents": 1000, "kind": "one_off", "description": "x"}), http.StatusNotFound, apierror.NotFound)

	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Not connected; only the owner connects.
	rec := call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.PaymentAccount](t, rec); a.Status != oapi.PaymentAccountStatusNotConnected || a.ConnectedAt != nil {
		t.Errorf("account = %+v", a)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, paymentAccountPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	for _, p := range []person{admin, staff} {
		requireError(t, call(t, api, p, http.MethodPost, paymentAccountPath(tenant)+"/onboarding", map[string]any{"locale": "en"}),
			http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusConflict, apierror.PaymentAccountRequired)

	rec = call(t, api, owner, http.MethodPost, paymentAccountPath(tenant)+"/onboarding", map[string]any{"locale": "fr"})
	requireStatus(t, rec, http.StatusOK)
	if link := decode[oapi.PaymentOnboarding](t, rec); link.Url != "https://app.example.test/fr/app/settings/payments?stripe=return" {
		t.Errorf("onboarding link = %s", link.Url)
	}
	var stripeAccount string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT provider_account_id FROM payment_accounts WHERE tenant_id = $1", tenant).Scan(&stripeAccount); err != nil {
		t.Fatal(err)
	}
	// Asking again uses the same account.
	requireStatus(t, call(t, api, owner, http.MethodPost, paymentAccountPath(tenant)+"/onboarding", map[string]any{"locale": "en"}), http.StatusOK)
	var accounts int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM payment_accounts WHERE tenant_id = $1", tenant).Scan(&accounts); err != nil || accounts != 1 {
		t.Errorf("%d accounts (%v), want 1", accounts, err)
	}

	// Still being set up until Stripe says otherwise: by the webhook, or
	// when the owner comes back.
	if a := decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)); a.Status != oapi.PaymentAccountStatusOnboarding {
		t.Errorf("before Stripe says: %+v", a)
	}
	stripeEvent(t, api, newEvent(stripeAccount, "account.updated", map[string]any{"id": stripeAccount, "charges_enabled": false, "details_submitted": true}))
	rec = call(t, api, owner, http.MethodPost, paymentAccountPath(tenant)+"/refresh", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.PaymentAccount](t, rec); a.Status != oapi.PaymentAccountStatusActive || !a.ChargesEnabled || a.ConnectedBy == nil || *a.ConnectedBy != owner.id {
		t.Errorf("after refreshing: %+v", a)
	}
	// A later event from Stripe changes it; one made before what Writ
	// knows (above, worked after the refresh or not) does not.
	restricted := newEvent(stripeAccount, "account.updated", map[string]any{"id": stripeAccount, "charges_enabled": false, "details_submitted": true})
	restricted["created"] = time.Now().Add(2 * time.Second).Unix()
	stripeEvent(t, api, restricted)
	deadline := time.Now().Add(15 * time.Second)
	for decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)).Status != oapi.PaymentAccountStatusOnboarding {
		if time.Now().After(deadline) {
			t.Fatal("a newer account.updated changed nothing")
		}
		time.Sleep(50 * time.Millisecond)
	}
	requireStatus(t, call(t, api, owner, http.MethodPost, paymentAccountPath(tenant)+"/refresh", nil), http.StatusOK)

	// Asking for a payment: checked, then a link.
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	stranger := addPerson(t, api, office.people["staff"], office.tenant.Id, map[string]any{"first_name": "Jo"})
	for field, body := range map[string]map[string]any{
		"amount_cents": {"amount_cents": 99, "kind": "one_off", "description": "Donation"},
		"description":  {"amount_cents": 2500, "kind": "one_off", "description": "Two\nlines"},
		"person_id":    {"amount_cents": 2500, "kind": "one_off", "description": "Donation", "person_id": stranger.Id},
	} {
		got := requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || (*got.Details)[0].Field == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, got.Details)
		}
	}
	requireError(t, call(t, api, volunteer, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": " Spring appeal ", "person_id": sam.Id})
	requireStatus(t, rec, http.StatusCreated)
	once := decode[oapi.Payment](t, rec)
	if once.Status != oapi.PaymentStatusOpen || once.Description != "Spring appeal" || once.CheckoutUrl == nil || once.ExpiresAt == nil ||
		once.PersonId == nil || *once.PersonId != sam.Id || once.RequestedBy == nil || *once.RequestedBy != staff.id || once.Currency != "cad" {
		t.Fatalf("payment = %+v", once)
	}
	session := checkoutOf(t, once.Id)
	if !strings.HasPrefix(*once.CheckoutUrl, "https://app.example.test/en/payments/thanks?session_id="+session) {
		t.Errorf("link = %s", *once.CheckoutUrl)
	}

	// The webhook takes only what Stripe signed, recently.
	completed := newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": session, "mode": "payment", "payment_status": "paid", "payment_intent": "pi_once1",
		"customer_details": map[string]any{"email": "sam.other@example.test", "name": "Sam Lee"},
	})
	requireError(t, stripeEventAt(t, api, completed, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, stripeEventAt(t, api, completed, func(b []byte) string { return stripehook.Sign(b, "whsec_wrong", time.Now()) }),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, stripeEventAt(t, api, completed, func(b []byte) string { return stripehook.Sign(b, testStripeSecret, time.Now().Add(-6*time.Minute)) }),
		http.StatusForbidden, apierror.PermissionDenied)
	// Paid: the named person's, with what the payer told Stripe. Sent
	// twice, it counts once.
	stripeEvent(t, api, completed)
	stripeEvent(t, api, completed)
	once = waitForPayment(t, api, staff, tenant, once.Id, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusPaid })
	if once.PaidAt == nil || once.CheckoutUrl != nil || once.PersonId == nil || *once.PersonId != sam.Id ||
		once.PayerEmail == nil || *once.PayerEmail != "sam.other@example.test" || once.PayerName == nil || *once.PayerName != "Sam Lee" {
		t.Errorf("paid = %+v", once)
	}

	// A monthly link for no one: paying it adds the payer, without consent
	// to email, and starts the monthly payments.
	rec = call(t, api, admin, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 1000, "kind": "monthly", "description": "Monthly giving", "language": "fr"})
	requireStatus(t, rec, http.StatusCreated)
	monthly := decode[oapi.Payment](t, rec)
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": checkoutOf(t, monthly.Id), "mode": "subscription", "payment_status": "paid", "subscription": "sub_monthly1",
		"invoice": "in_first1", "customer_details": map[string]any{"email": "riley@example.test", "name": "Riley Example"},
	}))
	monthly = waitForPayment(t, api, staff, tenant, monthly.Id, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusPaid })
	if monthly.SubscriptionStatus == nil || *monthly.SubscriptionStatus != oapi.SubscriptionStatusActive || monthly.PersonId == nil {
		t.Fatalf("monthly = %+v", monthly)
	}
	riley := getPerson(t, api, staff, tenant, *monthly.PersonId)
	if riley.FirstName != "Riley" || riley.Consent.Email != oapi.NotAsked {
		t.Errorf("payer added as %+v", riley)
	}

	// Its first invoice is the payment itself; the next month's is a new
	// payment, once.
	stripeEvent(t, api, newEvent(stripeAccount, "invoice.paid", map[string]any{
		"id": "in_first1", "billing_reason": "subscription_create", "amount_paid": 1000, "subscription": "sub_monthly1"}))
	renewal := newEvent(stripeAccount, "invoice.paid", map[string]any{
		"id": "in_second1", "billing_reason": "subscription_cycle", "amount_paid": 1000, "payment_intent": "pi_second1",
		"parent": map[string]any{"subscription_details": map[string]any{"subscription": "sub_monthly1"}}})
	stripeEvent(t, api, renewal)
	stripeEvent(t, api, newEvent(stripeAccount, "invoice.paid", renewal["data"].(map[string]any)["object"].(map[string]any)))
	var rileys []oapi.Payment
	deadline = time.Now().Add(15 * time.Second)
	for len(rileys) < 2 && time.Now().Before(deadline) {
		rileys = listPayments(t, api, staff, tenant, "?person_id="+monthly.PersonId.String())
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	rileys = listPayments(t, api, staff, tenant, "?person_id="+monthly.PersonId.String())
	if len(rileys) != 2 || rileys[0].Kind != oapi.Monthly || rileys[0].Description != "Monthly giving" || rileys[0].RequestedBy != nil ||
		rileys[0].Status != oapi.PaymentStatusPaid {
		t.Errorf("Riley's payments = %+v", rileys)
	}

	// Refunds and cancelling happen in Stripe; Writ records them.
	stripeEvent(t, api, newEvent(stripeAccount, "charge.refunded", map[string]any{"payment_intent": "pi_once1", "amount_refunded": 500}))
	once = waitForPayment(t, api, staff, tenant, once.Id, func(p oapi.Payment) bool { return p.RefundedCents == 500 })
	if once.Status != oapi.PaymentStatusPaid {
		t.Errorf("partly refunded = %+v", once)
	}
	stripeEvent(t, api, newEvent(stripeAccount, "charge.refunded", map[string]any{"payment_intent": "pi_once1", "amount_refunded": 2500}))
	waitForPayment(t, api, staff, tenant, once.Id, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusRefunded && p.RefundedCents == 2500 })
	stripeEvent(t, api, newEvent(stripeAccount, "customer.subscription.deleted", map[string]any{"id": "sub_monthly1"}))
	waitForPayment(t, api, staff, tenant, monthly.Id, func(p oapi.Payment) bool {
		return p.SubscriptionStatus != nil && *p.SubscriptionStatus == oapi.SubscriptionStatusCancelled
	})

	// A link not used expires.
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 5000, "kind": "one_off", "description": "Gala ticket"})
	requireStatus(t, rec, http.StatusCreated)
	unused := decode[oapi.Payment](t, rec)
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.expired", map[string]any{"id": checkoutOf(t, unused.Id)}))
	unused = waitForPayment(t, api, staff, tenant, unused.Id, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusExpired })
	if unused.CheckoutUrl != nil || unused.ExpiresAt != nil {
		t.Errorf("expired = %+v", unused)
	}

	// Events for accounts no one has, or of kinds Writ does not use, are
	// taken and ignored.
	stripeEvent(t, api, newEvent("acct_nobody1", "checkout.session.completed", map[string]any{"id": "cs_nobody1"}))
	stripeEvent(t, api, newEvent(stripeAccount, "payout.paid", map[string]any{"id": "po_1"}))
	requireError(t, stripeEventAt(t, api, map[string]any{"type": "account.updated"}, func(b []byte) string {
		return stripehook.Sign(b, testStripeSecret, time.Now())
	}), http.StatusBadRequest, apierror.BadRequest)

	// The list, newest first, a page at a time.
	all := listPayments(t, api, staff, tenant, "")
	if len(all) != 4 || all[0].Id != unused.Id {
		t.Errorf("payments = %d, first %v", len(all), all[0].Id)
	}
	rec = call(t, api, staff, http.MethodGet, paymentsPath(tenant)+"?limit=3", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PaymentPage](t, rec)
	if len(page.Data) != 3 || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page.Page)
	}
	if rest := listPayments(t, api, staff, tenant, "?limit=3&cursor="+*page.Page.NextCursor); len(rest) != 1 || rest[0].Id != once.Id {
		t.Errorf("second page = %+v", rest)
	}
	if mine := listPayments(t, api, staff, tenant, "?person_id="+sam.Id.String()); len(mine) != 1 || mine[0].Id != once.Id {
		t.Errorf("Sam's payments = %+v", mine)
	}

	// Recorded in the audit log, by kind and amount, with nobody's details.
	counts := map[string]int{}
	for _, a := range auditActions(t, tenant, owner) {
		if strings.Contains(a, "@example.test") || strings.Contains(a, "Riley") || strings.Contains(a, "Spring") {
			t.Errorf("personal data in the audit log: %s", a)
		}
		counts[strings.Fields(a)[0]]++
	}
	for action, want := range map[string]int{
		"payment_account.connected": 1, "payment.requested": 3, "payment.received": 3, "payment.refunded": 2, "payment_subscription.cancelled": 1,
	} {
		if counts[action] != want {
			t.Errorf("%s: %d in the audit log, want %d (%v)", action, counts[action], want, counts)
		}
	}

	// Another workspace sees none of it.
	other := newTeamOfKind(t, api, "Example Shop", oapi.TenantKindBusiness)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, paymentsPath(tenant)+"/"+once.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, paymentsPath(other.tenant.Id)+"/"+once.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	if got := listPayments(t, api, other.people["staff"], other.tenant.Id, ""); len(got) != 0 {
		t.Errorf("another workspace lists %d payments", len(got))
	}

	// Disconnecting: owners only; then no links, until connected again.
	requireError(t, call(t, api, admin, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, owner, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusNoContent)
	requireError(t, call(t, api, owner, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	if a := decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)); a.Status != oapi.PaymentAccountStatusNotConnected {
		t.Errorf("after disconnecting: %+v", a)
	}
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusConflict, apierror.PaymentAccountRequired)
	if n := len(listPayments(t, api, staff, tenant, "")); n != 4 {
		t.Errorf("after disconnecting, %d payments, want 4", n)
	}
}
