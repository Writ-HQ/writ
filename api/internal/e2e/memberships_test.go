package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func membershipTypesPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/membership-types"
}

func membershipsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/memberships"
}

func membershipPath(tenantID, id uuid.UUID) string {
	return membershipsPath(tenantID) + "/" + id.String()
}

func addMembershipType(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.MembershipType {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, membershipTypesPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.MembershipType](t, rec)
}

func addMembership(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Membership {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, membershipsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Membership](t, rec)
}

func getMembership(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Membership {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, membershipPath(tenantID, id), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Membership](t, rec)
}

func listMemberships(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []oapi.Membership {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, membershipsPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.MembershipPage](t, rec).Data
}

// waitForMembership reads a membership until done says it has changed.
func waitForMembership(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID, done func(oapi.Membership) bool) oapi.Membership {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		m := getMembership(t, api, as, tenantID, id)
		if done(m) {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("membership %s did not change: %+v", id, m)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func day(d *openapi_types.Date) string {
	if d == nil {
		return "none"
	}
	return d.Format(time.DateOnly)
}

// connectStripe connects the stand-in's Stripe account, ready to take
// payments, and returns its id.
func connectStripe(t *testing.T, api http.Handler, owner person, tenantID uuid.UUID) string {
	t.Helper()
	requireStatus(t, call(t, api, owner, http.MethodPost, paymentAccountPath(tenantID)+"/onboarding", map[string]any{"locale": "en"}), http.StatusOK)
	var account string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT provider_account_id FROM payment_accounts WHERE tenant_id = $1", tenantID).Scan(&account); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(t, api, owner, http.MethodPost, paymentAccountPath(tenantID)+"/refresh", nil), http.StatusOK)
	return account
}

func TestMemberships(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	// Noon in Toronto: the tenant's today is 15 June 2030.
	api.SetCaseClock(time.Date(2030, 6, 15, 16, 0, 0, 0, time.UTC))

	// An office has no memberships: the operations are not there.
	office := newTeam(t, api)
	requireError(t, call(t, api, office.people["owner"], http.MethodGet, membershipTypesPath(office.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, office.people["owner"], http.MethodGet, membershipsPath(office.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)

	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Types: owners and admins make them, and what is checked.
	requireError(t, call(t, api, volunteer, http.MethodGet, membershipTypesPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, membershipTypesPath(tenant), map[string]any{"name_en": "x", "term_months": 12}),
		http.StatusForbidden, apierror.PermissionDenied)
	for field, body := range map[string]map[string]any{
		"name_en":     {"name_en": "  ", "term_months": 12},
		"term_months": {"name_en": "x", "term_months": 5},
		"price_cents": {"name_en": "x", "term_months": 12, "price_cents": 50},
	} {
		got := requireError(t, call(t, api, owner, http.MethodPost, membershipTypesPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || (*got.Details)[0].Field == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, got.Details)
		}
	}
	annual := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": " Annual ", "name_fr": "Annuelle", "term_months": 12, "price_cents": 2500})
	if annual.NameEn == nil || *annual.NameEn != "Annual" || annual.TermMonths == nil || *annual.TermMonths != 12 || annual.Members != 0 {
		t.Errorf("annual = %+v", annual)
	}
	monthly := addMembershipType(t, api, admin, tenant, map[string]any{"name_en": "Monthly", "term_months": 1, "price_cents": 500})
	life := addMembershipType(t, api, owner, tenant, map[string]any{"name_fr": "À vie", "term_months": nil})
	if life.TermMonths != nil || life.PriceCents != nil || life.NameEn != nil {
		t.Errorf("life = %+v", life)
	}

	// A type's term changes only while no one has a membership of it.
	trial := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": "Trial", "term_months": 3})
	rec := call(t, api, owner, http.MethodPut, membershipTypesPath(tenant)+"/"+trial.Id.String(), map[string]any{"name_en": "Trial", "term_months": 6})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.MembershipType](t, rec); got.TermMonths == nil || *got.TermMonths != 6 {
		t.Errorf("trial = %+v", got)
	}

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	bea := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Bea"})
	chris := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Chris"})
	dana := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Dana"})
	eve := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Eve", "emails": []string{"eve@example.test"}})
	stranger := addPerson(t, api, office.people["staff"], office.tenant.Id, map[string]any{"first_name": "Jo"})

	// A first term, recorded by hand.
	requireError(t, call(t, api, volunteer, http.MethodPost, membershipsPath(tenant), map[string]any{"person_id": alex.Id, "type_id": annual.Id}),
		http.StatusForbidden, apierror.PermissionDenied)
	for field, body := range map[string]map[string]any{
		"person_id":    {"person_id": stranger.Id, "type_id": annual.Id},
		"type_id":      {"person_id": alex.Id, "type_id": uuid.New()},
		"starts_on":    {"person_id": alex.Id, "type_id": annual.Id, "starts_on": "2030-08-15"},
		"paid_by":      {"person_id": alex.Id, "type_id": annual.Id, "paid_by": "later", "starts_on": "2030-06-15"},
		"amount_cents": {"person_id": alex.Id, "type_id": annual.Id, "paid_by": "free", "amount_cents": 100},
	} {
		got := requireError(t, call(t, api, staff, http.MethodPost, membershipsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || (*got.Details)[0].Field == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, got.Details)
		}
	}
	ma := addMembership(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "type_id": annual.Id, "paid_by": "cash", "amount_cents": 2500, "note": "At the door"})
	if ma.Status != oapi.MembershipStatusActive || day(ma.JoinedOn) != "2030-06-15" || day(ma.EndsOn) != "2031-06-14" || len(ma.Terms) != 1 ||
		ma.Terms[0].PaidBy != oapi.MembershipPaidByCash || ma.Terms[0].Note != "At the door" || ma.Terms[0].RecordedBy == nil ||
		ma.Person.FirstName != "Alex" {
		t.Fatalf("alex = %+v", ma)
	}
	requireError(t, call(t, api, staff, http.MethodPost, membershipsPath(tenant), map[string]any{"person_id": alex.Id, "type_id": annual.Id}),
		http.StatusConflict, apierror.Conflict)

	requireError(t, call(t, api, owner, http.MethodPut, membershipTypesPath(tenant)+"/"+annual.Id.String(),
		map[string]any{"name_en": "Annual", "name_fr": "Annuelle", "term_months": 6, "price_cents": 2500}), http.StatusConflict, apierror.Conflict)
	// An API key reads memberships but never records one.
	_, viaKey := makeKey(t, api, owner, tenant, map[string]any{"name": "Members sync", "role": "staff"})
	if got := getMembership(t, api, viaKey, tenant, ma.Id); got.Id != ma.Id {
		t.Errorf("read with a key = %+v", got)
	}
	requireError(t, call(t, api, viaKey, http.MethodPost, membershipsPath(tenant), map[string]any{"person_id": bea.Id, "type_id": annual.Id}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, viaKey, http.MethodPost, membershipPath(tenant, ma.Id)+"/renew", map[string]any{"paid_by": "cash"}),
		http.StatusForbidden, apierror.PermissionDenied)

	// Renewed before it ends: the next term follows on.
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, ma.Id)+"/renew", map[string]any{"paid_by": "cheque", "amount_cents": 2500})
	requireStatus(t, rec, http.StatusOK)
	ma = decode[oapi.Membership](t, rec)
	if day(ma.JoinedOn) != "2030-06-15" || day(ma.EndsOn) != "2032-06-14" || len(ma.Terms) != 2 || day(&ma.Terms[0].StartsOn) != "2031-06-15" {
		t.Errorf("renewed = %+v", ma)
	}

	// Ending, lapsed, and what Today counts.
	mb := addMembership(t, api, staff, tenant, map[string]any{"person_id": bea.Id, "type_id": annual.Id, "starts_on": "2029-07-01"})
	mc := addMembership(t, api, staff, tenant, map[string]any{"person_id": chris.Id, "type_id": annual.Id, "starts_on": "2029-06-01"})
	// Its last day 30 days away: ending, as the reminder 30 days before says.
	gil := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Gil"})
	if mg := addMembership(t, api, staff, tenant, map[string]any{"person_id": gil.Id, "type_id": annual.Id, "starts_on": "2029-07-16"}); mg.Status != oapi.MembershipStatusEnding || day(mg.EndsOn) != "2030-07-15" {
		t.Errorf("gil = %+v", mg)
	}
	if mb.Status != oapi.MembershipStatusEnding || day(mb.EndsOn) != "2030-06-30" || mc.Status != oapi.MembershipStatusLapsed {
		t.Errorf("bea = %+v, chris = %+v", mb, mc)
	}
	if got := listMemberships(t, api, staff, tenant, "?status=ending"); len(got) != 2 || got[1].Id != mb.Id || len(got[0].Terms) != 0 || got[0].MonthlyPayments != nil {
		t.Errorf("ending = %+v", got)
	}
	counts := taskCounts(getToday(t, api, staff, tenant))
	if counts[oapi.MembershipsEnding] != 2 || counts[oapi.MembershipsLapsed] != 1 {
		t.Errorf("Today = %+v", counts)
	}
	if counts := taskCounts(getToday(t, api, volunteer, tenant)); counts[oapi.MembershipsEnding] != 0 {
		t.Errorf("a volunteer's Today = %+v", counts)
	}
	// A lapsed membership renews from today.
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, mc.Id)+"/renew", map[string]any{"paid_by": "etransfer"})
	requireStatus(t, rec, http.StatusOK)
	if mc = decode[oapi.Membership](t, rec); mc.Status != oapi.MembershipStatusActive || day(mc.EndsOn) != "2031-06-14" || day(mc.JoinedOn) != "2029-06-01" {
		t.Errorf("chris renewed = %+v", mc)
	}

	// Cancelled; a renewal takes it back.
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, mb.Id)+"/cancel", nil)
	requireStatus(t, rec, http.StatusOK)
	if mb = decode[oapi.Membership](t, rec); mb.Status != oapi.MembershipStatusCancelled || mb.CancelledBy == nil || mb.CancelledAt == nil {
		t.Errorf("cancelled = %+v", mb)
	}
	requireError(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, mb.Id)+"/cancel", nil), http.StatusConflict, apierror.Conflict)
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, mb.Id)+"/renew", map[string]any{"paid_by": "free"})
	requireStatus(t, rec, http.StatusOK)
	if mb = decode[oapi.Membership](t, rec); mb.Status != oapi.MembershipStatusActive || mb.CancelledAt != nil || day(mb.EndsOn) != "2031-06-30" {
		t.Errorf("taken back = %+v", mb)
	}

	// For life: no end, and no second term.
	md := addMembership(t, api, staff, tenant, map[string]any{"person_id": dana.Id, "type_id": life.Id})
	if md.Status != oapi.MembershipStatusActive || md.EndsOn != nil || md.Terms[0].EndsOn != nil {
		t.Errorf("for life = %+v", md)
	}
	requireError(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, md.Id)+"/renew", map[string]any{"paid_by": "free"}),
		http.StatusConflict, apierror.Conflict)

	// Paid by a link: pending until it is paid.
	me := addMembership(t, api, staff, tenant, map[string]any{"person_id": eve.Id, "type_id": monthly.Id, "paid_by": "later"})
	if me.Status != oapi.MembershipStatusPending || me.JoinedOn != nil || len(me.Terms) != 0 {
		t.Errorf("pending = %+v", me)
	}
	requireError(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, me.Id)+"/payment-link", nil), http.StatusConflict, apierror.PaymentAccountRequired)
	stripeAccount := connectStripe(t, api, owner, tenant)
	requireError(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, md.Id)+"/payment-link", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, volunteer, http.MethodPost, membershipPath(tenant, me.Id)+"/payment-link", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, me.Id)+"/payment-link", map[string]any{})
	requireStatus(t, rec, http.StatusCreated)
	link := decode[oapi.Payment](t, rec)
	if link.Kind != oapi.Monthly || link.AmountCents != 500 || link.Description != "Membership: Monthly" || link.MembershipId == nil ||
		*link.MembershipId != me.Id || link.PersonId == nil || *link.PersonId != eve.Id {
		t.Fatalf("link = %+v", link)
	}
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": checkoutOf(t, link.Id), "mode": "subscription", "payment_status": "paid", "subscription": "sub_member1",
		"invoice": "in_member1", "customer_details": map[string]any{"email": "eve@example.test", "name": "Eve Example"},
	}))
	me = waitForMembership(t, api, staff, tenant, me.Id, func(m oapi.Membership) bool { return len(m.Terms) == 1 })
	term := me.Terms[0]
	if me.JoinedOn == nil || term.PaidBy != oapi.MembershipPaidByPayment || term.PaymentId == nil || *term.PaymentId != link.Id ||
		term.AmountCents == nil || *term.AmountCents != 500 || term.RecordedBy != nil ||
		day(term.EndsOn) != memberships.TermEnd(term.StartsOn.Time, new(int(1))).Format(time.DateOnly) {
		t.Errorf("paid = %+v", me)
	}
	// Paid monthly: its last day is at most 30 days away, but it is never
	// ending, nor counted on Today. (The worker adds terms on the real
	// clock, so the API looks on it too.)
	api.SetCaseClock(time.Now())
	if got := getMembership(t, api, staff, tenant, me.Id); got.Status != oapi.MembershipStatusActive {
		t.Errorf("monthly = %+v", got)
	}
	if got := listMemberships(t, api, staff, tenant, "?status=ending"); len(got) != 0 {
		t.Errorf("ending with a monthly one = %+v", got)
	}
	if counts := taskCounts(getToday(t, api, staff, tenant)); counts[oapi.MembershipsEnding] != 0 {
		t.Errorf("Today with a monthly one = %+v", counts)
	}
	api.SetCaseClock(time.Date(2030, 6, 15, 16, 0, 0, 0, time.UTC))

	// The next month's payment adds a month, once.
	renewal := newEvent(stripeAccount, "invoice.paid", map[string]any{
		"id": "in_member2", "billing_reason": "subscription_cycle", "amount_paid": 500, "payment_intent": "pi_member2",
		"parent": map[string]any{"subscription_details": map[string]any{"subscription": "sub_member1"}}})
	stripeEvent(t, api, renewal)
	stripeEvent(t, api, newEvent(stripeAccount, "invoice.paid", renewal["data"].(map[string]any)["object"].(map[string]any)))
	me = waitForMembership(t, api, staff, tenant, me.Id, func(m oapi.Membership) bool { return len(m.Terms) == 2 })
	time.Sleep(300 * time.Millisecond)
	me = getMembership(t, api, staff, tenant, me.Id)
	if len(me.Terms) != 2 || me.Terms[0].StartsOn.Time != me.Terms[1].EndsOn.AddDate(0, 0, 1) || day(me.EndsOn) != day(me.Terms[0].EndsOn) {
		t.Errorf("after the second month = %+v", me)
	}
	if me.MonthlyPayments == nil || !*me.MonthlyPayments {
		t.Errorf("Stripe takes the payments, but monthly_payments = %v", me.MonthlyPayments)
	}
	// Cancelled in Writ, a payment Stripe still takes adds its month but
	// does not take the cancellation back.
	requireStatus(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, me.Id)+"/cancel", nil), http.StatusOK)
	stripeEvent(t, api, newEvent(stripeAccount, "invoice.paid", map[string]any{
		"id": "in_member4", "billing_reason": "subscription_cycle", "amount_paid": 500, "payment_intent": "pi_member4",
		"parent": map[string]any{"subscription_details": map[string]any{"subscription": "sub_member1"}}}))
	me = waitForMembership(t, api, staff, tenant, me.Id, func(m oapi.Membership) bool { return len(m.Terms) == 3 })
	if me.Status != oapi.MembershipStatusCancelled || me.CancelledAt == nil {
		t.Errorf("cancelled, then paid monthly = %+v", me)
	}
	if ma := getMembership(t, api, staff, tenant, ma.Id); ma.MonthlyPayments == nil || *ma.MonthlyPayments {
		t.Errorf("paid by hand: monthly_payments = %v", ma.MonthlyPayments)
	}

	// A one-off link in French, for a membership already held: a term
	// after the current one.
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, ma.Id)+"/payment-link", map[string]any{"language": "fr"})
	requireStatus(t, rec, http.StatusCreated)
	link = decode[oapi.Payment](t, rec)
	if link.Kind != oapi.OneOff || link.AmountCents != 2500 || link.Description != "Adhésion : Annuelle" {
		t.Errorf("French link = %+v", link)
	}
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": checkoutOf(t, link.Id), "mode": "payment", "payment_status": "paid", "payment_intent": "pi_member3",
	}))
	ma = waitForMembership(t, api, staff, tenant, ma.Id, func(m oapi.Membership) bool { return len(m.Terms) == 3 })
	if day(ma.EndsOn) != "2033-06-14" || ma.Terms[0].PaidBy != oapi.MembershipPaidByPayment {
		t.Errorf("paid again = %+v", ma)
	}

	// Merging two people: the kept one has both types, and one membership
	// of the type they shared, with every term.
	frank := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Frank"})
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Frank"})
	mf := addMembership(t, api, staff, tenant, map[string]any{"person_id": frank.Id, "type_id": annual.Id, "starts_on": "2030-01-01", "paid_by": "cash"})
	mdup := addMembership(t, api, staff, tenant, map[string]any{"person_id": dup.Id, "type_id": annual.Id, "starts_on": "2029-03-01", "paid_by": "cash"})
	addMembership(t, api, staff, tenant, map[string]any{"person_id": dup.Id, "type_id": life.Id})
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, mdup.Id)+"/payment-link", map[string]any{})
	requireStatus(t, rec, http.StatusCreated)
	dupLink := decode[oapi.Payment](t, rec)
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, frank.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	franks := listMemberships(t, api, staff, tenant, "?person_id="+frank.Id.String())
	if len(franks) != 2 {
		t.Fatalf("Frank's = %+v", franks)
	}
	mf = getMembership(t, api, staff, tenant, mf.Id)
	if day(mf.JoinedOn) != "2029-03-01" || day(mf.EndsOn) != "2030-12-31" || len(mf.Terms) != 2 {
		t.Errorf("merged = %+v", mf)
	}
	// The link asked for the duplicate's membership pays for the kept one.
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": checkoutOf(t, dupLink.Id), "mode": "payment", "payment_status": "paid", "payment_intent": "pi_member5",
	}))
	mf = waitForMembership(t, api, staff, tenant, mf.Id, func(m oapi.Membership) bool { return len(m.Terms) == 3 })
	if day(mf.EndsOn) != "2031-12-31" || mf.Terms[0].PaymentId == nil || *mf.Terms[0].PaymentId != dupLink.Id {
		t.Errorf("paid after the merge = %+v", mf)
	}

	// A membership deleted after its link was made: paying it makes the
	// person a member again rather than losing the payment.
	hal := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Hal"})
	mh := addMembership(t, api, staff, tenant, map[string]any{"person_id": hal.Id, "type_id": annual.Id, "paid_by": "later"})
	rec = call(t, api, staff, http.MethodPost, membershipPath(tenant, mh.Id)+"/payment-link", map[string]any{})
	requireStatus(t, rec, http.StatusCreated)
	halLink := decode[oapi.Payment](t, rec)
	requireStatus(t, call(t, api, admin, http.MethodDelete, membershipPath(tenant, mh.Id), nil), http.StatusNoContent)
	stripeEvent(t, api, newEvent(stripeAccount, "checkout.session.completed", map[string]any{
		"id": checkoutOf(t, halLink.Id), "mode": "payment", "payment_status": "paid", "payment_intent": "pi_member6",
	}))
	deadline := time.Now().Add(15 * time.Second)
	var hals []oapi.Membership
	for len(hals) == 0 && time.Now().Before(deadline) {
		hals = listMemberships(t, api, staff, tenant, "?person_id="+hal.Id.String())
		time.Sleep(50 * time.Millisecond)
	}
	if len(hals) != 1 || hals[0].Id == mh.Id {
		t.Fatalf("Hal's after paying = %+v", hals)
	}
	if got := getMembership(t, api, staff, tenant, hals[0].Id); len(got.Terms) != 1 || got.Terms[0].PaymentId == nil || *got.Terms[0].PaymentId != halLink.Id {
		t.Errorf("Hal's new membership = %+v", got)
	}
	if got := listMemberships(t, api, staff, tenant, "?person_id="+dup.Id.String()); len(got) != 0 {
		t.Errorf("the duplicate's = %+v", got)
	}

	// Types count their members, and an archived one takes no more.
	rec = call(t, api, owner, http.MethodPut, membershipTypesPath(tenant)+"/"+annual.Id.String(),
		map[string]any{"name_en": "Annual", "name_fr": "Annuelle", "term_months": 12, "price_cents": 2500, "archived": true})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.MembershipType](t, rec); !got.Archived || got.Members != 5 {
		t.Errorf("archived = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodPost, membershipsPath(tenant), map[string]any{"person_id": eve.Id, "type_id": annual.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Deleting is for owners and admins; another workspace sees nothing.
	requireError(t, call(t, api, staff, http.MethodDelete, membershipPath(tenant, md.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	other := newTeamOfKind(t, api, "Example Choir", oapi.TenantKindAdvocacy)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, membershipPath(other.tenant.Id, md.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodDelete, membershipPath(other.tenant.Id, md.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, call(t, api, admin, http.MethodDelete, membershipPath(tenant, md.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, membershipPath(tenant, md.Id), nil), http.StatusNotFound, apierror.NotFound)
}

func TestMembershipReminders(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id

	// Only a workspace with the nonprofit pack has the switch.
	office := newTeam(t, api)
	requireError(t, putAutomatic(t, api, office.people["owner"], office.tenant.Id, "membership_ending", map[string]any{"enabled": false}),
		http.StatusNotFound, apierror.NotFound)
	if all := listAutomatic(t, api, owner, tenant); len(all) != 4 || all[oapi.MembershipEnding].Enabled {
		t.Fatalf("switches = %+v", all)
	}
	putMailSettings(t, api, owner, tenant)
	requireStatus(t, putAutomatic(t, api, owner, tenant, "membership_ending", map[string]any{
		"enabled": true,
		"en":      map[string]any{"subject": "Your {membership} membership", "body": "Hello {first_name}, it ends on {end_date}."},
		"fr":      map[string]any{"subject": "Votre adhésion {membership}", "body": "Bonjour {first_name}, elle prend fin le {end_date}."},
	}), http.StatusOK)

	annual := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": "Annual", "name_fr": "Annuelle", "term_months": 12})
	monthly := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": "Monthly", "term_months": 1})
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	y, m, d := time.Now().In(toronto).Date()
	noon := time.Date(y, m, d, 12, 0, 0, 0, toronto)
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	// Three members, opted in: one ending in 30 days, one today, one in 10
	// days; one never asked; and one paying monthly, whom a payment renews.
	member := func(name, email, language string, endsIn int, optIn bool, typeID openapi_types.UUID) oapi.Membership {
		p := addPerson(t, api, staff, tenant, map[string]any{"first_name": name, "emails": []string{email}, "language": language})
		if optIn {
			recordConsent(t, api, staff, tenant, p.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
		}
		ms := addMembership(t, api, staff, tenant, map[string]any{"person_id": p.Id, "type_id": typeID, "starts_on": "2020-01-01"})
		if _, err := db.Superuser.Exec(t.Context(), "UPDATE person_memberships SET ends_on = $2 WHERE id = $1", ms.Id, today.AddDate(0, 0, endsIn)); err != nil {
			t.Fatal(err)
		}
		return ms
	}
	member("Sam", "sam@example.test", "en", 30, true, annual.Id)
	member("Léa", "lea@example.test", "fr", 0, true, annual.Id)
	member("Kim", "kim@example.test", "en", 10, true, annual.Id)
	member("Riley", "riley@example.test", "en", 30, false, annual.Id)
	member("Max", "max@example.test", "en", 0, true, monthly.Id)

	runDaily(t, box, tenant, messaging.AutomaticMembershipEnding, noon)
	runDaily(t, box, tenant, messaging.AutomaticMembershipEnding, noon.Add(time.Hour))
	sam := box.only(t, "sam@example.test")
	if sam.Subject != "Your Annual membership" || !strings.Contains(sam.Text, "Hello Sam, it ends on "+monthsEN[today.AddDate(0, 0, 30).Month()-1]) ||
		sam.Unsubscribe == "" || sam.Tags["automatic"] != "membership_ending" {
		t.Errorf("Sam's reminder = %+v", sam)
	}
	if lea := box.only(t, "lea@example.test"); lea.Subject != "Votre adhésion Annuelle" || !strings.Contains(lea.Text, "Bonjour Léa, elle prend fin le") {
		t.Errorf("Léa's reminder = %+v", lea)
	}
	for _, to := range []string{"kim@example.test", "riley@example.test", "max@example.test"} {
		if n := len(box.to(to)); n != 0 {
			t.Errorf("%s was sent %d reminders", to, n)
		}
	}
}

var monthsEN = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

func TestMembershipTimelineAndExport(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id

	annual := addMembershipType(t, api, owner, tenant, map[string]any{"name_en": "Annual", "name_fr": "Annuelle", "term_months": 12})
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Bea"})
	ms := addMembership(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "type_id": annual.Id, "paid_by": "cash"})
	// Cancelled, taken back by a renewal, and cancelled again.
	for _, paidBy := range []string{"cheque", "cash"} {
		requireStatus(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, ms.Id)+"/renew", map[string]any{"paid_by": paidBy}), http.StatusOK)
		requireStatus(t, call(t, api, staff, http.MethodPost, membershipPath(tenant, ms.Id)+"/cancel", nil), http.StatusOK)
	}
	ms = getMembership(t, api, staff, tenant, ms.Id)

	// The timeline, newest first, one page at a time: both cancellations
	// stay, though the renewal took the first back.
	items := membershipTimeline(t, api, staff, tenant, alex.Id)
	kinds := []oapi.TimelineItemKind{
		oapi.TimelineItemKindMembershipCancelled, oapi.TimelineItemKindMembershipRenewed,
		oapi.TimelineItemKindMembershipCancelled, oapi.TimelineItemKindMembershipRenewed, oapi.TimelineItemKindMembershipStarted,
	}
	if len(items) != len(kinds) {
		t.Fatalf("timeline = %+v", items)
	}
	for i, it := range items {
		m := it.Membership
		if it.Kind != kinds[i] || m == nil || m.Id != ms.Id || m.NameEn == nil || *m.NameEn != "Annual" || it.By == nil || it.By.Id != staff.id {
			t.Errorf("item %d = %+v (%+v)", i, it, m)
		}
	}
	for _, i := range []int{0, 2} {
		if c := items[i].Membership; c.StartsOn != nil || c.PaidBy != nil || items[i].Id == ms.Id {
			t.Errorf("cancelled %d = %+v (%s)", i, c, items[i].Id)
		}
	}
	if items[0].Id == items[2].Id {
		t.Errorf("one cancellation twice: %s", items[0].Id)
	}
	if r := items[1].Membership; r.PaidBy == nil || *r.PaidBy != oapi.MembershipPaidByCash || day(r.EndsOn) != day(ms.EndsOn) {
		t.Errorf("renewed = %+v", r)
	}

	// After a merge, the term recorded first started the membership, even
	// when the other person's term began earlier.
	dee := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Dee"})
	eli := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Eli"})
	addMembership(t, api, staff, tenant, map[string]any{"person_id": dee.Id, "type_id": annual.Id, "paid_by": "cash"})
	addMembership(t, api, staff, tenant, map[string]any{"person_id": eli.Id, "type_id": annual.Id, "paid_by": "cash", "starts_on": "2020-01-01"})
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, dee.Id)+"/merge", map[string]any{"duplicate_id": eli.Id}), http.StatusOK)
	merged := membershipTimeline(t, api, staff, tenant, dee.Id)
	if len(merged) != 2 || merged[0].Kind != oapi.TimelineItemKindMembershipRenewed || day(merged[0].Membership.StartsOn) != "2020-01-01" ||
		merged[1].Kind != oapi.TimelineItemKindMembershipStarted {
		t.Errorf("merged timeline = %+v", merged)
	}
	// An office has no memberships to show.
	office := newTeam(t, api)
	jo := addPerson(t, api, office.people["staff"], office.tenant.Id, map[string]any{"first_name": "Jo"})
	rec := call(t, api, office.people["staff"], http.MethodGet, personPath(office.tenant.Id, jo.Id)+"/timeline?show=memberships", nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.TimelinePage](t, rec).Data; len(got) != 0 {
		t.Errorf("an office's timeline = %+v", got)
	}

	// The export has a Memberships column.
	e := askForExport(t, api, owner, tenant, map[string]any{"language": "en"})
	if e = waitForExport(t, api, owner, tenant, e.Id); e.Status != oapi.ExportStatusReady {
		t.Fatalf("export = %+v", e)
	}
	rows := records(t, download(t, api, owner, tenant, e.Id).Bytes())
	col := slices.Index(rows[0], "Memberships")
	if col < 0 {
		t.Fatalf("headings = %v", rows[0])
	}
	cells := map[string]string{}
	for _, r := range rows[1:] {
		cells[r[0]] = r[col]
	}
	if cells["Alex"] != "Annual (Cancelled, last day "+day(ms.EndsOn)+")" || cells["Bea"] != "" || cells["Dee"] == "" {
		t.Errorf("memberships = %q", cells)
	}
}

// membershipTimeline reads a person's membership timeline one item a page.
func membershipTimeline(t *testing.T, api http.Handler, as person, tenant, personID uuid.UUID) []oapi.TimelineItem {
	t.Helper()
	var items []oapi.TimelineItem
	cursor := ""
	for {
		q := "?show=memberships&limit=1"
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		rec := call(t, api, as, http.MethodGet, personPath(tenant, personID)+"/timeline"+q, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.TimelinePage](t, rec)
		items = append(items, page.Data...)
		if page.Page.NextCursor == nil {
			return items
		}
		cursor = *page.Page.NextCursor
	}
}
