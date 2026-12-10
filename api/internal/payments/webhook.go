package payments

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// This file is Stripe's webhook. No one is signed in: an event names a
// connected account, which finds the workspace through a database
// function (find_payment_account), and is kept inside that workspace as
// Writ itself (database.WithSystem) for EventWorker to work through.

// handledEvents are the events Writ uses; Stripe's others are ignored.
var handledEvents = map[string]bool{
	"account.updated":                          true,
	"account.application.deauthorized":         true,
	"checkout.session.completed":               true,
	"checkout.session.async_payment_succeeded": true,
	"checkout.session.async_payment_failed":    true,
	"checkout.session.expired":                 true,
	"invoice.paid":                             true,
	"customer.subscription.deleted":            true,
	"charge.refunded":                          true,
}

// Receive keeps an event from Stripe to be worked through. body is the
// request body as it arrived, signature its Stripe-Signature. Events of
// kinds Writ does not use, for accounts no workspace has, or sent twice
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
	if !handledEvents[e.Type] || e.Account == "" {
		return nil
	}
	var found paymentsdb.FindPaymentAccountRow
	err = database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = paymentsdb.New(tx).FindPaymentAccount(ctx, e.Account)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("finding the account", err)
	}
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		id, err := paymentsdb.New(tx).InsertEvent(ctx, paymentsdb.InsertEventParams{ProviderEventID: e.ID, Type: e.Type, Payload: body})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // sent before
		}
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, EventArgs{TenantID: found.TenantID, EventID: id}, nil)
		return err
	})
	return wrap("keeping an event", err)
}
