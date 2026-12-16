package helcim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// This file is Helcim's Recurring API as a workspace's monthly payments
// use it (decision 0089): one payment plan per account, and a
// subscription per payer, each read back with its payments. Writ's own
// billing has its own calls (package billing), made with Writ's token.

// Plan is the part of a payment plan Writ reads.
type Plan struct {
	ID            string
	Type          string
	Status        string
	Currency      string
	BillingPeriod string
	Increments    int
}

// Monthly reports whether the plan bills every month, in Canadian
// dollars, and can take new subscriptions.
func (p Plan) Monthly() bool {
	return strings.EqualFold(p.Type, "subscription") && strings.EqualFold(p.Status, "active") &&
		strings.EqualFold(p.Currency, "CAD") && strings.EqualFold(p.BillingPeriod, "monthly") && p.Increments == 1
}

type helcimPlan struct {
	ID            json.Number `json:"id"`
	Type          string      `json:"type"`
	Status        string      `json:"status"`
	Currency      string      `json:"currency"`
	BillingPeriod string      `json:"billingPeriod"`
	Increments    int         `json:"billingPeriodIncrements"`
}

func decodePlan(raw json.RawMessage) (Plan, error) {
	var p helcimPlan
	if err := json.Unmarshal(raw, &p); err != nil || !IDShape.MatchString(p.ID.String()) {
		return Plan{}, fmt.Errorf("%w: Helcim's payment plan is not what Writ reads", ErrUnavailable)
	}
	return Plan{
		ID: p.ID.String(), Type: p.Type, Status: p.Status, Currency: p.Currency, BillingPeriod: p.BillingPeriod,
		Increments: p.Increments,
	}, nil
}

// Plan reads a payment plan.
func (c *Client) Plan(ctx context.Context, token, id string) (Plan, error) {
	if !IDShape.MatchString(id) {
		return Plan{}, ErrNotFound
	}
	var raw json.RawMessage
	if err := c.Do(ctx, token, http.MethodGet, "/payment-plans/"+id, nil, nil, "", &raw); err != nil {
		return Plan{}, err
	}
	return decodePlan(One(raw))
}

// NewMonthlyPlan is a payment plan for monthly payments of any amount:
// each subscription sets its own (a plan's recurring amount of zero).
type NewMonthlyPlan struct {
	Name        string
	Description string
}

// CreateMonthlyPlan makes a payment plan that bills each subscription
// every month from the day it starts, by card, without tax, for ever.
// Helcim takes no idempotency key for plans.
func (c *Client) CreateMonthlyPlan(ctx context.Context, token string, p NewMonthlyPlan) (Plan, error) {
	var raw json.RawMessage
	err := c.Do(ctx, token, http.MethodPost, "/payment-plans", nil, map[string]any{"paymentPlans": []any{map[string]any{
		"name": p.Name, "description": p.Description, "type": "subscription", "status": "active",
		"billingPeriod": "monthly", "billingPeriodIncrements": 1, "dateBilling": "Sign-up", "termType": "forever",
		"recurringAmount": 0, "paymentMethod": "card", "taxType": "no_tax",
	}}}, "", &raw)
	if err != nil {
		return Plan{}, err
	}
	return decodePlan(One(raw))
}

// Subscription is the part of a subscription Writ reads, with its
// payments when they were asked for.
type Subscription struct {
	ID           string
	CustomerCode string
	PlanID       string
	// Status is Helcim's: active, paused, cancelled, term_ending or
	// term_ended.
	Status   string
	Payments []SubscriptionPayment
}

// Ended reports whether Helcim takes no more payments on it.
func (s Subscription) Ended() bool {
	switch strings.ToLower(s.Status) {
	case "cancelled", "term_ended":
		return true
	}
	return false
}

// SubscriptionPayment is one of a subscription's payments.
type SubscriptionPayment struct {
	// Number counts the subscription's payments from 1.
	Number int
	// Status is Helcim's: approved, declined, failed or waiting.
	Status string
	// Amount is as Helcim gives it, in dollars: "25.00".
	Amount    string
	Processed time.Time
}

// Approved reports whether Helcim took the payment.
func (p SubscriptionPayment) Approved() bool { return strings.EqualFold(p.Status, "approved") }

// Cents is the amount in cents, if it is one.
func (p SubscriptionPayment) Cents() (int64, bool) { return cents(p.Amount) }

type helcimSubscription struct {
	ID            json.Number     `json:"id"`
	CustomerCode  string          `json:"customerCode"`
	PaymentPlanID json.Number     `json:"paymentPlanId"`
	Status        string          `json:"status"`
	Payments      json.RawMessage `json:"payments"`
}

type helcimSubscriptionPayment struct {
	PaymentNumber int             `json:"paymentNumber"`
	Status        string          `json:"status"`
	Amount        json.RawMessage `json:"amount"`
	DateProcessed string          `json:"dateProcessed"`
}

func decodeSubscription(raw json.RawMessage) (Subscription, error) {
	var s helcimSubscription
	if err := json.Unmarshal(raw, &s); err != nil || !IDShape.MatchString(s.ID.String()) {
		return Subscription{}, fmt.Errorf("%w: Helcim's subscription is not what Writ reads", ErrUnavailable)
	}
	out := Subscription{ID: s.ID.String(), CustomerCode: s.CustomerCode, PlanID: s.PaymentPlanID.String(), Status: s.Status}
	payments := bytes.TrimSpace(s.Payments)
	if len(payments) > 0 && payments[0] == '{' {
		payments = append(append([]byte{'['}, payments...), ']')
	}
	var list []helcimSubscriptionPayment
	if len(payments) > 0 && string(payments) != "null" {
		if err := json.Unmarshal(payments, &list); err != nil {
			return Subscription{}, fmt.Errorf("%w: Helcim's subscription payments are not what Writ reads", ErrUnavailable)
		}
	}
	for _, p := range list {
		processed, _ := ParseTime(p.DateProcessed)
		out.Payments = append(out.Payments, SubscriptionPayment{
			Number: p.PaymentNumber, Status: p.Status, Amount: strings.Trim(string(p.Amount), `" `), Processed: processed,
		})
	}
	return out, nil
}

// NewSubscription is a subscription to start: the customer's default
// card is charged amount every month from start (a day in Helcim's time
// zone).
type NewSubscription struct {
	PlanID       string
	CustomerCode string
	AmountCents  int64
	Start        time.Time
}

// Subscribe starts a subscription. key makes a retry safe: Helcim
// answers a key used before with an error, not a second subscription.
func (c *Client) Subscribe(ctx context.Context, token string, s NewSubscription, key string) (Subscription, error) {
	plan, err := strconv.ParseInt(s.PlanID, 10, 64)
	if err != nil || !IDShape.MatchString(s.PlanID) {
		return Subscription{}, fmt.Errorf("helcim: plan id %q is not Helcim's", s.PlanID)
	}
	var raw json.RawMessage
	err = c.Do(ctx, token, http.MethodPost, "/subscriptions", nil, map[string]any{"subscriptions": []any{map[string]any{
		"dateActivated": s.Start.Format(time.DateOnly), "paymentPlanId": plan, "customerCode": s.CustomerCode,
		"recurringAmount": Dollars(s.AmountCents), "paymentMethod": "card",
	}}}, key, &raw)
	if err != nil {
		return Subscription{}, err
	}
	return decodeSubscription(One(raw))
}

// Subscription reads a subscription with its payments.
func (c *Client) Subscription(ctx context.Context, token, id string) (Subscription, error) {
	if !IDShape.MatchString(id) {
		return Subscription{}, ErrNotFound
	}
	var raw json.RawMessage
	q := url.Values{"includeSubObjects": {"true"}}
	if err := c.Do(ctx, token, http.MethodGet, "/subscriptions/"+id, q, nil, "", &raw); err != nil {
		return Subscription{}, err
	}
	return decodeSubscription(One(raw))
}

// SubscriptionsOf lists a customer's subscriptions, without their
// payments; none is an empty list.
func (c *Client) SubscriptionsOf(ctx context.Context, token, customerCode string) ([]Subscription, error) {
	var raw json.RawMessage
	q := url.Values{"customerCode": {customerCode}, "limit": {"100"}}
	err := c.Do(ctx, token, http.MethodGet, "/subscriptions", q, nil, "", &raw)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Subscription
	for _, item := range Many(raw) {
		s, err := decodeSubscription(item)
		if err != nil {
			return nil, err
		}
		if s.CustomerCode == customerCode {
			out = append(out, s)
		}
	}
	return out, nil
}

// CancelSubscription cancels a subscription.
func (c *Client) CancelSubscription(ctx context.Context, token, id string) error {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || !IDShape.MatchString(id) {
		return ErrNotFound
	}
	return c.Do(ctx, token, http.MethodPatch, "/subscriptions", nil,
		map[string]any{"subscriptions": []any{map[string]any{"id": n, "status": "cancelled"}}}, "", nil)
}

// Dollars writes cents as Helcim's amount, a JSON number: 25.00.
func Dollars(cents int64) json.Number {
	return json.Number(fmt.Sprintf("%d.%02d", cents/100, cents%100))
}
