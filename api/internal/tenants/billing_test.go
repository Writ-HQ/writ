package tenants

import (
	"testing"
	"time"
)

func TestBillingReadOnly(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Nanosecond), now.Add(time.Nanosecond)
	for name, c := range map[string]struct {
		billing Billing
		want    bool
	}{
		"comped":              {Billing{Status: BillingComped}, false},
		"on a trial":          {Billing{Status: BillingTrial, TrialEndsAt: &after}, false},
		"the moment it ends":  {Billing{Status: BillingTrial, TrialEndsAt: &now}, true},
		"after it ended":      {Billing{Status: BillingTrial, TrialEndsAt: &before}, true},
		"a trial with no end": {Billing{Status: BillingTrial}, false},
		"subscribed":          {Billing{Status: BillingActive}, false},
		"past due, in grace":  {Billing{Status: BillingPastDue, GraceEndsAt: &after}, false},
		"past due, grace up":  {Billing{Status: BillingPastDue, GraceEndsAt: &now}, true},
		"past due, no grace":  {Billing{Status: BillingPastDue}, false},
		"ended":               {Billing{Status: BillingEnded}, true},
		"suspended, comped":   {Billing{Status: BillingComped, SuspendedAt: &before}, true},
		"suspended, paying":   {Billing{Status: BillingActive, SuspendedAt: &before}, true},
	} {
		if got := c.billing.ReadOnly(now); got != c.want {
			t.Errorf("%s: read-only = %v, want %v", name, got, c.want)
		}
	}
}

func TestNewBilling(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 123456789, time.UTC)
	for _, kind := range Kinds {
		if b := newBilling(false, kind, now); b.Status != BillingComped || b.TrialEndsAt != nil {
			t.Errorf("%s starts %+v with trials off, want comped", kind, b)
		}
		b := newBilling(true, kind, now)
		if kind == KindCampaign {
			if b.Status != BillingComped || b.TrialEndsAt != nil {
				t.Errorf("a campaign starts %+v, want comped", b)
			}
			continue
		}
		want := time.Date(2026, 12, 24, 15, 0, 0, 123456000, time.UTC)
		if b.Status != BillingTrial || b.TrialEndsAt == nil || !b.TrialEndsAt.Equal(want) {
			t.Errorf("%s starts %+v, want a trial until %v", kind, b, want)
		}
	}
}

func TestDueNotice(t *testing.T) {
	end := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for _, c := range []struct {
		before time.Duration
		want   TrialNotice
		ok     bool
	}{
		{14 * day, "", false},
		{7*day + time.Second, "", false},
		{7 * day, NoticeDays7, true},
		{3 * day, NoticeDays7, true},
		{2 * day, NoticeDays2, true},
		{time.Second, NoticeDays2, true},
		{0, NoticeEnded, true},
		{-30 * day, NoticeEnded, true},
	} {
		got, ok := DueNotice(end, end.Add(-c.before))
		if got != c.want || ok != c.ok {
			t.Errorf("%v before the end: %q %v, want %q %v", c.before, got, ok, c.want, c.ok)
		}
	}
}
