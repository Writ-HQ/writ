package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/Writ-HQ/writ/api/internal/helcim"
)

// PlanName is the payment plan Writ makes in a workspace's Helcim account
// for its monthly payments (decision 0089). Each subscription on it sets
// its own amount.
const PlanName = "Writ monthly payments"

const planDescription = "Made by Writ for monthly payments asked for in Writ. Each subscription sets its own amount."

// subscriptionError maps the helcim package's errors for a subscription:
// none by that id is errNoSubscription.
func subscriptionError(err error) error {
	if errors.Is(err, helcim.ErrNotFound) {
		return fmt.Errorf("%w: %w", errNoSubscription, err)
	}
	return providerError(err)
}

// MonthlyPlan reads the plan Writ made before, and makes one if Helcim no
// longer has it as a monthly plan.
func (h *Helcim) MonthlyPlan(ctx context.Context, token, planID string) (string, error) {
	if planID != "" {
		p, err := h.client.Plan(ctx, token, planID)
		switch {
		case err == nil && p.Monthly():
			return p.ID, nil
		case err != nil && !errors.Is(err, helcim.ErrNotFound):
			return "", providerError(err)
		}
	}
	p, err := h.client.CreateMonthlyPlan(ctx, token, helcim.NewMonthlyPlan{Name: PlanName, Description: planDescription})
	if err != nil {
		return "", providerError(err)
	}
	if !p.Monthly() {
		return "", fmt.Errorf("%w: plan %s", errPlanUnusable, p.ID)
	}
	return p.ID, nil
}

// Subscribe starts a subscription.
func (h *Helcim) Subscribe(ctx context.Context, token string, s helcim.NewSubscription, key string) (helcim.Subscription, error) {
	sub, err := h.client.Subscribe(ctx, token, s, key)
	return sub, providerError(err)
}

// Subscription reads a subscription with its payments.
func (h *Helcim) Subscription(ctx context.Context, token, id string) (helcim.Subscription, error) {
	sub, err := h.client.Subscription(ctx, token, id)
	return sub, subscriptionError(err)
}

// SubscriptionsOf lists a customer's subscriptions.
func (h *Helcim) SubscriptionsOf(ctx context.Context, token, customerCode string) ([]helcim.Subscription, error) {
	list, err := h.client.SubscriptionsOf(ctx, token, customerCode)
	return list, providerError(err)
}

// CancelSubscription cancels a subscription.
func (h *Helcim) CancelSubscription(ctx context.Context, token, id string) error {
	return subscriptionError(h.client.CancelSubscription(ctx, token, id))
}

// standInRecurring is the stand-in's plans and subscriptions, kept in one
// file.
type standInRecurring struct {
	NextID        int64                           `json:"next_id"`
	Plans         []string                        `json:"plans"`
	Subscriptions map[string]*standInSubscription `json:"subscriptions"`
	Keys          map[string]string               `json:"keys"`
}

type standInSubscription struct {
	CustomerCode string                       `json:"customer_code"`
	PlanID       string                       `json:"plan_id"`
	AmountCents  int64                        `json:"amount_cents"`
	Start        string                       `json:"start"`
	Status       string                       `json:"status"`
	Payments     []helcim.SubscriptionPayment `json:"payments"`
}

func (s *StandIn) recurringPath() string { return filepath.Join(s.dir, "recurring.json") }

// recurring runs change on the stand-in's plans and subscriptions and
// keeps them, holding the lock.
func (s *StandIn) recurring(change func(r *standInRecurring) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := standInRecurring{NextID: 500_000, Subscriptions: map[string]*standInSubscription{}, Keys: map[string]string{}}
	data, err := os.ReadFile(s.recurringPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
	}
	if err := change(&r); err != nil {
		return err
	}
	data, err = json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.recurringPath(), data, 0o600)
}

func (r *standInRecurring) newID() string {
	r.NextID++
	return strconv.FormatInt(r.NextID, 10)
}

func (sub *standInSubscription) toHelcim(id string) helcim.Subscription {
	return helcim.Subscription{
		ID: id, CustomerCode: sub.CustomerCode, PlanID: sub.PlanID, Status: sub.Status,
		Payments: slices.Clone(sub.Payments),
	}
}

// MonthlyPlan returns planID if the stand-in made it, or a new plan.
func (s *StandIn) MonthlyPlan(ctx context.Context, token, planID string) (string, error) {
	if err := s.Check(ctx, token); err != nil {
		return "", err
	}
	var out string
	err := s.recurring(func(r *standInRecurring) error {
		if planID != "" && slices.Contains(r.Plans, planID) {
			out = planID
			return nil
		}
		out = r.newID()
		r.Plans = append(r.Plans, out)
		return nil
	})
	return out, err
}

// Subscribe starts a subscription on one of the stand-in's plans. A key
// used before is refused, as Helcim refuses it.
func (s *StandIn) Subscribe(ctx context.Context, token string, n helcim.NewSubscription, key string) (helcim.Subscription, error) {
	if err := s.Check(ctx, token); err != nil {
		return helcim.Subscription{}, err
	}
	var out helcim.Subscription
	err := s.recurring(func(r *standInRecurring) error {
		if _, used := r.Keys[key]; used || key == "" {
			return fmt.Errorf("%w: the stand-in refuses an idempotency key used before", ErrProviderUnavailable)
		}
		if !slices.Contains(r.Plans, n.PlanID) || n.CustomerCode == "" || n.AmountCents <= 0 {
			return fmt.Errorf("%w: the stand-in refuses this subscription", ErrProviderUnavailable)
		}
		id := r.newID()
		r.Keys[key] = id
		sub := &standInSubscription{
			CustomerCode: n.CustomerCode, PlanID: n.PlanID, AmountCents: n.AmountCents, Start: n.Start.Format(time.DateOnly),
			Status: "active",
		}
		r.Subscriptions[id] = sub
		out = sub.toHelcim(id)
		return nil
	})
	return out, err
}

// Subscription reads a subscription with its payments.
func (s *StandIn) Subscription(ctx context.Context, token, id string) (helcim.Subscription, error) {
	if err := s.Check(ctx, token); err != nil {
		return helcim.Subscription{}, err
	}
	var out helcim.Subscription
	err := s.recurring(func(r *standInRecurring) error {
		sub, ok := r.Subscriptions[id]
		if !ok {
			return errNoSubscription
		}
		out = sub.toHelcim(id)
		return nil
	})
	return out, err
}

// SubscriptionsOf lists a customer's subscriptions, oldest first.
func (s *StandIn) SubscriptionsOf(ctx context.Context, token, customerCode string) ([]helcim.Subscription, error) {
	if err := s.Check(ctx, token); err != nil {
		return nil, err
	}
	var out []helcim.Subscription
	err := s.recurring(func(r *standInRecurring) error {
		for id, sub := range r.Subscriptions {
			if sub.CustomerCode == customerCode {
				out = append(out, sub.toHelcim(id))
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b helcim.Subscription) int { return compareIDs(a.ID, b.ID) })
	return out, err
}

func compareIDs(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// CancelSubscription cancels a subscription.
func (s *StandIn) CancelSubscription(ctx context.Context, token, id string) error {
	if err := s.Check(ctx, token); err != nil {
		return err
	}
	return s.changeSubscription(id, func(sub *standInSubscription) { sub.Status = "cancelled" })
}

func (s *StandIn) changeSubscription(id string, change func(sub *standInSubscription)) error {
	return s.recurring(func(r *standInRecurring) error {
		sub, ok := r.Subscriptions[id]
		if !ok {
			return errNoSubscription
		}
		change(sub)
		return nil
	})
}

// TakeMonth adds a payment to a subscription, approved unless declined,
// as Helcim does each month: for tests and development.
func (s *StandIn) TakeMonth(id string, declined bool) error {
	return s.changeSubscription(id, func(sub *standInSubscription) {
		status := "approved"
		if declined {
			status = "declined"
		}
		sub.Payments = append(sub.Payments, helcim.SubscriptionPayment{
			Number: len(sub.Payments) + 1, Status: status, Amount: string(dollars(sub.AmountCents)),
			Processed: s.now().In(helcim.Zone).Truncate(time.Second),
		})
	})
}

// CancelInHelcim cancels a subscription as someone would in Helcim's
// own pages: for tests.
func (s *StandIn) CancelInHelcim(id string) error {
	return s.changeSubscription(id, func(sub *standInSubscription) { sub.Status = "cancelled" })
}
