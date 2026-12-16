package billing

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation(time.DateTime, s, helcimZone)
	if err != nil {
		panic(err)
	}
	return t
}

func TestStatusOf(t *testing.T) {
	now := at("2027-01-10 09:00:00")
	later, earlier := now.Add(48*time.Hour), now.Add(-time.Hour)
	cancelled := func(status SubscriptionStatus, end time.Time) *billingdb.BillingSubscription {
		return &billingdb.BillingSubscription{Status: string(status), CancelAtPeriodEnd: true, CurrentPeriodEnd: &end}
	}
	for name, c := range map[string]struct {
		helcim   string
		failing  bool
		existing *billingdb.BillingSubscription
		want     SubscriptionStatus
	}{
		"active":                         {"active", false, nil, SubscriptionActive},
		"ending its term":                {"term_ending", false, nil, SubscriptionActive},
		"a payment failed":               {"active", true, nil, SubscriptionPastDue},
		"paused":                         {"paused", false, nil, SubscriptionEnded},
		"cancelled by Helcim":            {"cancelled", false, nil, SubscriptionEnded},
		"term ended":                     {"term_ended", false, nil, SubscriptionEnded},
		"cancelled with time left":       {"cancelled", false, cancelled(SubscriptionActive, later), SubscriptionActive},
		"cancelled, time up":             {"cancelled", false, cancelled(SubscriptionActive, earlier), SubscriptionEnded},
		"replaced by another plan":       {"cancelled", false, cancelled(SubscriptionEnded, later), SubscriptionEnded},
		"a status Writ does not know":    {"something new", false, nil, SubscriptionPending},
		"failed but no longer billing":   {"paused", true, nil, SubscriptionEnded},
		"cancelled in Helcim, not by us": {"cancelled", false, &billingdb.BillingSubscription{Status: "active", CurrentPeriodEnd: &later}, SubscriptionEnded},
	} {
		if got := statusOf(c.helcim, c.failing, c.existing, now); got != c.want {
			t.Errorf("%s: statusOf = %s, want %s", name, got, c.want)
		}
	}
}

func TestTenantStatus(t *testing.T) {
	subs := func(statuses ...SubscriptionStatus) []billingdb.BillingSubscription {
		out := make([]billingdb.BillingSubscription, len(statuses))
		for i, s := range statuses {
			out[i].Status = string(s)
		}
		return out
	}
	for name, c := range map[string]struct {
		subs []billingdb.BillingSubscription
		want tenants.BillingStatus
		ok   bool
	}{
		"none":                     {subs(), "", false},
		"only pending":             {subs(SubscriptionPending), "", false},
		"active":                   {subs(SubscriptionActive), tenants.BillingActive, true},
		"an old one ended, active": {subs(SubscriptionEnded, SubscriptionActive), tenants.BillingActive, true},
		"past due":                 {subs(SubscriptionEnded, SubscriptionPastDue), tenants.BillingPastDue, true},
		"ended":                    {subs(SubscriptionPending, SubscriptionEnded), tenants.BillingEnded, true},
	} {
		got, ok := tenantStatus(c.subs)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %q, %v; want %q, %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestHoldsPlace(t *testing.T) {
	for name, c := range map[string]struct {
		row  billingdb.BillingSubscription
		want bool
	}{
		"active":                   {billingdb.BillingSubscription{Status: "active", ProviderStatus: "active"}, true},
		"past due":                 {billingdb.BillingSubscription{Status: "past_due", ProviderStatus: "active"}, true},
		"paused":                   {billingdb.BillingSubscription{Status: "ended", ProviderStatus: "paused"}, true},
		"cancelled":                {billingdb.BillingSubscription{Status: "ended", ProviderStatus: "cancelled"}, false},
		"cancelled with time left": {billingdb.BillingSubscription{Status: "active", ProviderStatus: "cancelled", CancelAtPeriodEnd: true}, false},
		"pending":                  {billingdb.BillingSubscription{Status: "pending", ProviderStatus: "new"}, false},
	} {
		if got := holdsPlace(c.row); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	subs := []billingdb.BillingSubscription{
		{ProviderSubscriptionID: "3", Status: "active", CancelAtPeriodEnd: true},
		{ProviderSubscriptionID: "2", Status: "past_due"},
		{ProviderSubscriptionID: "1", Status: "active"},
	}
	if c := current(subs); c == nil || c.ProviderSubscriptionID != "2" {
		t.Errorf("current = %+v, want the latest live one not cancelled", c)
	}
	if c := current(subs[:1]); c != nil {
		t.Errorf("current of a cancelled one = %+v", c)
	}
}

func TestParsePlans(t *testing.T) {
	p, err := ParsePlans(" monthly=1001 , yearly=1002")
	if err != nil || p[Monthly] != "1001" || p[Yearly] != "1002" {
		t.Fatalf("ParsePlans = %v, %v", p, err)
	}
	if plan, ok := p.planOf("1002"); !ok || plan != Yearly {
		t.Errorf("planOf(1002) = %s, %v", plan, ok)
	}
	if _, ok := p.planOf("9999"); ok {
		t.Error("an unknown plan id has a plan")
	}
	if got := (Plans{Yearly: "1002"}).Plans(); len(got) != 1 || got[0] != Yearly {
		t.Errorf("Plans = %v", got)
	}
	if p, err := ParsePlans(""); err != nil || p != nil {
		t.Errorf("empty = %v, %v", p, err)
	}
	for _, bad := range []string{"weekly=1001", "monthly=price_x", "monthly", "monthly=1,monthly=2", "monthly=-1"} {
		if _, err := ParsePlans(bad); err == nil {
			t.Errorf("ParsePlans(%q) accepted", bad)
		}
	}
}

func TestStartDay(t *testing.T) {
	now := at("2027-01-10 09:00:00")
	day := func(s string) time.Time { return dayOf(at(s + " 00:00:00")) }
	trial := func(end time.Time) tenants.Billing {
		return tenants.Billing{Status: tenants.BillingTrial, TrialEndsAt: &end}
	}
	paidTo := func(end time.Time, status SubscriptionStatus) []billingdb.BillingSubscription {
		return []billingdb.BillingSubscription{{Status: string(status), CancelAtPeriodEnd: true, CurrentPeriodEnd: &end}}
	}
	for name, c := range map[string]struct {
		bill tenants.Billing
		subs []billingdb.BillingSubscription
		want time.Time
	}{
		"no trial":                     {tenants.Billing{Status: tenants.BillingEnded}, nil, day("2027-01-10")},
		"a trial ending on the 14th":   {trial(at("2027-01-14 15:00:00")), nil, day("2027-01-15")},
		"a trial that ended":           {trial(at("2027-01-09 15:00:00")), nil, day("2027-01-10")},
		"paid until the 20th":          {tenants.Billing{Status: tenants.BillingActive}, paidTo(at("2027-01-20 12:00:00"), SubscriptionActive), day("2027-01-20")},
		"paid time already up":         {tenants.Billing{Status: tenants.BillingActive}, paidTo(at("2027-01-09 12:00:00"), SubscriptionActive), day("2027-01-10")},
		"an ended one counts for none": {tenants.Billing{Status: tenants.BillingEnded}, paidTo(at("2027-01-20 12:00:00"), SubscriptionEnded), day("2027-01-10")},
		"the later of the two":         {trial(at("2027-01-25 08:00:00")), paidTo(at("2027-01-20 12:00:00"), SubscriptionActive), day("2027-01-26")},
	} {
		if got := startDay(c.bill, c.subs, now); !got.Equal(c.want) {
			t.Errorf("%s: startDay = %s, want %s", name, got, c.want)
		}
	}
}

func TestTransaction(t *testing.T) {
	check := Transaction{Status: "APPROVED", Type: "verify", CardType: "VI", CardNumber: "4124939990"}
	if !check.approvedCheck() || !(Transaction{Status: "approval", Type: "VERIFY"}).approvedCheck() {
		t.Error("an approved card check is not one")
	}
	for _, other := range []Transaction{{Status: "DECLINED", Type: "verify"}, {Status: "APPROVED", Type: "purchase"}, {}} {
		if other.approvedCheck() {
			t.Errorf("%+v is an approved card check", other)
		}
	}
	if brand, last4 := check.card(); brand == nil || *brand != "VI" || last4 == nil || *last4 != "9990" {
		t.Errorf("card = %v, %v", brand, last4)
	}
	if brand, last4 := (Transaction{CardType: "V I", CardNumber: "12"}).card(); brand != nil || last4 != nil {
		t.Errorf("odd card = %v, %v", brand, last4)
	}
}

func TestHelcimDates(t *testing.T) {
	id := uuid.MustParse("0193f1b2-7c4d-7e8f-9a0b-1c2d3e4f5a6b")
	if k := idempotencyKey(id); len(k) != 25 || k != "0193f1b27c4d7e8f9a0b1c2d3" {
		t.Errorf("idempotencyKey = %q", k)
	}
	noon := parseDay("2027-02-07")
	if noon == nil || noon.In(helcimZone).Hour() != 12 {
		t.Fatalf("parseDay = %v", noon)
	}
	// Noon in Mountain time is the same date from Victoria to St. John's.
	for _, zone := range []string{"America/Vancouver", "America/Toronto", "America/Halifax", "America/St_Johns"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		if d := noon.In(loc).Day(); d != 7 {
			t.Errorf("in %s the date is the %d", zone, d)
		}
	}
	for _, empty := range []string{"", "0000-00-00", "1970-01-01", "soon"} {
		if parseDay(empty) != nil {
			t.Errorf("parseDay(%q) is a date", empty)
		}
	}
	if got, ok := parseTime("2027-02-04 11:40:21"); !ok || !got.Equal(at("2027-02-04 11:40:21")) {
		t.Errorf("parseTime = %v, %v", got, ok)
	}
	if _, ok := parseTime("0000-00-00 00:00:00"); ok {
		t.Error("an empty time parsed")
	}
}
