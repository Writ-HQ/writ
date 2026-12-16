package e2e

import (
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
)

// monthlyRow is a monthly payment's subscription as Writ keeps it.
type monthlyRow struct {
	helcimID, customerCode *string
	startsOn               time.Time
	stopPending            bool
	planID                 *string
}

func readMonthly(t *testing.T, paymentID uuid.UUID) monthlyRow {
	t.Helper()
	var r monthlyRow
	if err := db.Superuser.QueryRow(t.Context(), `SELECT s.provider_subscription_id, s.customer_code, s.starts_on, s.stop_pending, a.plan_id
		FROM payments p JOIN payment_subscriptions s ON s.id = p.subscription_id JOIN payment_accounts a ON a.id = s.account_id
		WHERE p.id = $1`, paymentID).Scan(&r.helcimID, &r.customerCode, &r.startsOn, &r.stopPending, &r.planID); err != nil {
		t.Fatal(err)
	}
	return r
}

// waitForMonthly waits for a payment's subscription to reach a status.
func waitForMonthly(t *testing.T, api http.Handler, as person, tenantID, paymentID uuid.UUID, status oapi.SubscriptionStatus) oapi.Payment {
	t.Helper()
	return waitForPayment(t, api, as, tenantID, paymentID, func(p oapi.Payment) bool {
		return p.SubscriptionStatus != nil && *p.SubscriptionStatus == status
	})
}

// waitForStopped waits until Helcim has heard of a stop.
func waitForStopped(t *testing.T, paymentID uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for readMonthly(t, paymentID).stopPending {
		if time.Now().After(deadline) {
			t.Fatalf("payment %s: Helcim was not told of the stop", paymentID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// runRenewals reads a workspace's monthly payments back from the stand-in
// now, as the hourly job does, and waits for it to finish.
func runRenewals(t *testing.T, tenantID uuid.UUID) {
	t.Helper()
	runJob(t, payments.RenewalsArgs{TenantID: tenantID})
}

// runJob queues a job and waits for the worker to finish it.
func runJob(t *testing.T, args river.JobArgs) {
	t.Helper()
	client, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Insert(t.Context(), args, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		var state string
		if err := db.Superuser.QueryRow(t.Context(), "SELECT state FROM river.river_job WHERE id = $1", res.Job.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		switch state {
		case "completed":
			return
		case "discarded", "cancelled", "retryable":
			t.Fatalf("the %s job is %s", args.Kind(), state)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the %s job is still %s", args.Kind(), state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func subscriptionActions(t *testing.T, tenantID uuid.UUID) map[string]int {
	t.Helper()
	rows, err := db.Superuser.Query(t.Context(),
		"SELECT action FROM audit_log WHERE tenant_id = $1 AND entity_type = 'payment_subscription'", tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out[a]++
	}
	return out
}

func TestMonthlyPayments(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	ctx := t.Context()

	tm := newTeamOfKind(t, api, "Example Animal Rescue", oapi.TenantKindCharity)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	connectHelcim(t, api, owner, tenant)

	// A monthly link for no one: the page says it is monthly, and asks
	// who pays.
	rec := call(t, api, staff, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 1500, "kind": "monthly", "description": "Monthly giving"})
	requireStatus(t, rec, http.StatusCreated)
	gift := decode[oapi.Payment](t, rec)
	if gift.Kind != oapi.Monthly || gift.SubscriptionStatus != nil || gift.CheckoutUrl == nil {
		t.Fatalf("monthly link = %+v", gift)
	}
	if l := previewLink(t, api, payToken(t, gift)); l.Kind != oapi.Monthly || !l.AsksPayer || l.AmountCents != 1500 {
		t.Errorf("preview = %+v", l)
	}

	// Paid on the page: Helcim keeps the card on a customer of the
	// attempt's own, and Writ starts the later months from next month on
	// the workspace's plan, which it makes.
	if l := payLink(t, api, gift, map[string]any{"payer_name": "Robin Example", "payer_email": "robin@example.test"}); l.Status != oapi.PaymentLinkStatusPaid {
		t.Fatalf("paid = %+v", l)
	}
	gift = waitForMonthly(t, api, staff, tenant, gift.Id, oapi.SubscriptionStatusActive)
	if gift.Status != oapi.PaymentStatusPaid || gift.PersonId == nil || !gift.SubscriptionStoppable {
		t.Errorf("first month = %+v", gift)
	}
	robin := readMonthly(t, gift.Id)
	if robin.helcimID == nil || robin.customerCode == nil || len(*robin.customerCode) != 17 || robin.planID == nil ||
		robin.startsOn.Before(time.Now().AddDate(0, 0, 27)) || robin.startsOn.After(time.Now().AddDate(0, 0, 32)) {
		t.Fatalf("subscription = %+v", robin)
	}
	subs, err := testPayments.SubscriptionsOf(ctx, testHelcimToken, *robin.customerCode)
	if err != nil || len(subs) != 1 || subs[0].ID != *robin.helcimID || subs[0].PlanID != *robin.planID || subs[0].Ended() {
		t.Fatalf("in Helcim = %+v, %v", subs, err)
	}

	// A second, for a known person, uses the same plan.
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2000, "kind": "monthly", "description": "Monthly giving", "person_id": sam.Id, "language": "fr"})
	requireStatus(t, rec, http.StatusCreated)
	samGift := decode[oapi.Payment](t, rec)
	payLink(t, api, samGift, nil)
	waitForMonthly(t, api, staff, tenant, samGift.Id, oapi.SubscriptionStatusActive)
	samRow := readMonthly(t, samGift.Id)
	if samRow.planID == nil || *samRow.planID != *robin.planID || *samRow.customerCode == *robin.customerCode {
		t.Errorf("second subscription = %+v", samRow)
	}

	// Helcim takes the second month and declines the third: the job
	// records the one it took, once, as a payment of its own.
	if err := testPayments.TakeMonth(*robin.helcimID, false); err != nil {
		t.Fatal(err)
	}
	if err := testPayments.TakeMonth(*robin.helcimID, true); err != nil {
		t.Fatal(err)
	}
	runRenewals(t, tenant)
	runRenewals(t, tenant)
	mine := listPayments(t, api, staff, tenant, "?person_id="+gift.PersonId.String())
	if len(mine) != 2 || mine[1].Id != gift.Id {
		t.Fatalf("Robin's payments = %+v", mine)
	}
	month := mine[0]
	if month.Kind != oapi.Monthly || month.Status != oapi.PaymentStatusPaid || month.AmountCents != 1500 || month.Description != "Monthly giving" ||
		month.RequestedBy != nil || month.PaidAt == nil || month.CheckoutUrl != nil || month.SubscriptionStatus == nil ||
		*month.SubscriptionStatus != oapi.SubscriptionStatusActive || !month.SubscriptionStoppable {
		t.Errorf("second month = %+v", month)
	}

	// Stopping: owners, admins and staff, from any month; not a payment
	// made once, and only once.
	requireError(t, call(t, api, volunteer, http.MethodPost, paymentsPath(tenant)+"/"+month.Id.String()+"/stop", nil),
		http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 1000, "kind": "one_off", "description": "Donation"})
	requireStatus(t, rec, http.StatusCreated)
	once := decode[oapi.Payment](t, rec)
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant)+"/"+once.Id.String()+"/stop", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant)+"/"+uuid.New().String()+"/stop", nil), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant)+"/"+month.Id.String()+"/stop", nil)
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.Payment](t, rec); p.SubscriptionStatus == nil || *p.SubscriptionStatus != oapi.SubscriptionStatusCancelled || p.Status != oapi.PaymentStatusPaid ||
		p.SubscriptionStoppable {
		t.Errorf("stopped = %+v", p)
	}
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant)+"/"+gift.Id.String()+"/stop", nil), http.StatusConflict, apierror.Conflict)
	waitForStopped(t, gift.Id)
	if got, err := testPayments.Subscription(ctx, testHelcimToken, *robin.helcimID); err != nil || !got.Ended() {
		t.Errorf("in Helcim after stopping = %+v, %v", got, err)
	}

	// Cancelled in Helcim: the next read says so.
	if err := testPayments.CancelInHelcim(*samRow.helcimID); err != nil {
		t.Fatal(err)
	}
	runRenewals(t, tenant)
	waitForMonthly(t, api, staff, tenant, samGift.Id, oapi.SubscriptionStatusCancelled)

	// A one-month membership is paid monthly; cancelling the membership
	// stops its payments.
	monthly := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": "Monthly", "term_months": 1, "price_cents": 500})
	member := addMembership(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "type_id": monthly.Id, "paid_by": "later"})
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, member.Id)+"/payment-link", map[string]any{})
	requireStatus(t, rec, http.StatusCreated)
	dues := decode[oapi.Payment](t, rec)
	if dues.Kind != oapi.Monthly {
		t.Fatalf("membership link = %+v", dues)
	}
	payLink(t, api, dues, nil)
	waitForMonthly(t, api, staff, tenant, dues.Id, oapi.SubscriptionStatusActive)
	member = waitForMembership(t, api, staff, tenant, member.Id, func(m oapi.Membership) bool { return len(m.Terms) == 1 })
	if member.MonthlyPayments == nil || !*member.MonthlyPayments {
		t.Errorf("paying monthly: monthly_payments = %v", member.MonthlyPayments)
	}
	duesRow := readMonthly(t, dues.Id)
	if err := testPayments.TakeMonth(*duesRow.helcimID, false); err != nil {
		t.Fatal(err)
	}
	runRenewals(t, tenant)
	member = waitForMembership(t, api, staff, tenant, member.Id, func(m oapi.Membership) bool { return len(m.Terms) == 2 })
	requireStatus(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, member.Id)+"/cancel", nil), http.StatusOK)
	waitForMonthly(t, api, staff, tenant, dues.Id, oapi.SubscriptionStatusCancelled)
	waitForStopped(t, dues.Id)
	if got, err := testPayments.Subscription(ctx, testHelcimToken, *duesRow.helcimID); err != nil || !got.Ended() {
		t.Errorf("membership's payments in Helcim after cancelling = %+v, %v", got, err)
	}
	if m := getMembership(t, api, staff, tenant, member.Id); m.MonthlyPayments == nil || *m.MonthlyPayments {
		t.Errorf("cancelled: monthly_payments = %v", m.MonthlyPayments)
	}

	// Without a Helcim account to start them on, the later months fail,
	// and the team sees it on the payment.
	var waiting uuid.UUID
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO payment_subscriptions (tenant_id, account_id, provider, customer_code, starts_on,
		amount_cents, status) SELECT tenant_id, id, 'helcim', 'WRIT-0000000000AA', current_date + 30, 1200, 'starting'
		FROM payment_accounts WHERE tenant_id = $1 AND disconnected_at IS NULL RETURNING id`, tenant).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(t, api, owner, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusNoContent)
	runJob(t, payments.SubscribeArgs{TenantID: tenant, SubscriptionID: waiting})
	var status string
	if err := db.Superuser.QueryRow(ctx, "SELECT status FROM payment_subscriptions WHERE id = $1", waiting).Scan(&status); err != nil || status != "failed" {
		t.Errorf("without an account: status %q (%v)", status, err)
	}

	// Each start, stop and failure is in the audit log.
	if got := subscriptionActions(t, tenant); got["payment_subscription.started"] != 3 || got["payment_subscription.stopped"] != 2 ||
		got["payment_subscription.cancelled"] != 1 || got["payment_subscription.failed"] != 1 {
		t.Errorf("audited = %v", got)
	}
}
