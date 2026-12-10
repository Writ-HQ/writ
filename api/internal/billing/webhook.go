package billing

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// This file is Stripe's billing webhook: an endpoint of its own on Writ's
// Stripe account, with its own secret, apart from the payments module's
// endpoint for the workspaces' connected accounts. No one is signed in:
// an event names a customer, which finds the workspace through a
// database function (find_billing_customer), and is kept inside that
// workspace as Writ itself (database.WithSystem) for EventWorker to work
// through.

// handledEvents are the events Writ uses; Stripe's others are ignored.
// Each carries a subscription, whose status says all Writ needs.
var handledEvents = map[string]bool{
	"customer.subscription.created": true,
	"customer.subscription.updated": true,
	"customer.subscription.deleted": true,
	"customer.subscription.paused":  true,
	"customer.subscription.resumed": true,
}

var subscriptionIDShape = regexp.MustCompile(`^sub_[A-Za-z0-9_]{1,250}$`)

// Receive keeps an event from Stripe to be worked through. body is the
// request body as it arrived, signature its Stripe-Signature. Events of
// kinds Writ does not use, for customers no workspace has, or sent twice
// are ignored.
func (s *Service) Receive(ctx context.Context, body []byte, signature string) error {
	if s.opts.WebhookSecret == "" {
		return ErrWebhookOff
	}
	e, err := stripehook.Read(body, signature, s.opts.WebhookSecret, s.now())
	switch {
	case errors.Is(err, stripehook.ErrBadSignature):
		return ErrBadSignature
	case err != nil:
		return ErrBadWebhook
	}
	// Events from connected accounts are the payments module's, never
	// billing's.
	if !handledEvents[e.Type] || e.Account != "" {
		return nil
	}
	var sub subscriptionObject
	if err := json.Unmarshal(e.Data.Object, &sub); err != nil {
		return ErrBadWebhook
	}
	var tenant uuid.UUID
	err = database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		tenant, err = billingdb.New(tx).FindCustomer(ctx, sub.Customer)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("finding the customer", err)
	}
	err = database.WithSystem(ctx, s.db, tenant, func(tx pgx.Tx) error {
		id, err := billingdb.New(tx).InsertEvent(ctx, billingdb.InsertEventParams{ProviderEventID: e.ID, Type: e.Type, Payload: body})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // sent before
		}
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, EventArgs{TenantID: tenant, EventID: id}, nil)
		return err
	})
	return wrap("keeping an event", err)
}
