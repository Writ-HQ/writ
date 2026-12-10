package billing

import (
	"testing"

	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestStatusOf(t *testing.T) {
	for stripeStatus, want := range map[string]SubscriptionStatus{
		"active":             SubscriptionActive,
		"trialing":           SubscriptionActive,
		"past_due":           SubscriptionPastDue,
		"unpaid":             SubscriptionPastDue,
		"canceled":           SubscriptionEnded,
		"paused":             SubscriptionEnded,
		"incomplete":         SubscriptionPending,
		"incomplete_expired": SubscriptionPending,
		"something new":      SubscriptionPending,
	} {
		if got := statusOf(stripeStatus); got != want {
			t.Errorf("statusOf(%q) = %s, want %s", stripeStatus, got, want)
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

func TestRank(t *testing.T) {
	if SubscriptionPending.rank() >= SubscriptionActive.rank() || SubscriptionActive.rank() != SubscriptionPastDue.rank() ||
		SubscriptionPastDue.rank() >= SubscriptionEnded.rank() {
		t.Error("ranks are not pending < active = past due < ended")
	}
}

func TestHoldsPlace(t *testing.T) {
	for name, c := range map[string]struct {
		status, providerStatus string
		want                   bool
	}{
		"active":    {"active", "active", true},
		"in trial":  {"active", "trialing", true},
		"past due":  {"past_due", "past_due", true},
		"paused":    {"ended", "paused", true},
		"cancelled": {"ended", "canceled", false},
		"pending":   {"pending", "incomplete", false},
	} {
		r := billingdb.BillingSubscription{Status: c.status, ProviderStatus: c.providerStatus}
		if got := holdsPlace(r); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestParsePrices(t *testing.T) {
	p, err := ParsePrices(" monthly=price_m1 , yearly=price_y1")
	if err != nil || p[Monthly] != "price_m1" || p[Yearly] != "price_y1" {
		t.Fatalf("ParsePrices = %v, %v", p, err)
	}
	if plan, ok := p.planOf("price_y1"); !ok || plan != Yearly {
		t.Errorf("planOf(price_y1) = %s, %v", plan, ok)
	}
	if _, ok := p.planOf("price_other"); ok {
		t.Error("an unknown price has a plan")
	}
	if got := (Prices{Yearly: "price_y1"}).Plans(); len(got) != 1 || got[0] != Yearly {
		t.Errorf("Plans = %v", got)
	}
	if p, err := ParsePrices(""); err != nil || p != nil {
		t.Errorf("empty = %v, %v", p, err)
	}
	for _, bad := range []string{"weekly=price_x", "monthly=prod_x", "monthly", "monthly=price_a,monthly=price_b"} {
		if _, err := ParsePrices(bad); err == nil {
			t.Errorf("ParsePrices(%q) accepted", bad)
		}
	}
}
