package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// This file is Stripe's webhook. No one is signed in: an event names a
// connected account, which finds the workspace through a database
// function (find_payment_account), and is kept inside that workspace as
// Writ itself (database.WithSystem) for EventWorker to work through.

// SignatureTolerance is how old a signed event may be: Stripe's default.
const SignatureTolerance = 5 * time.Minute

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

var eventIDShape = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,250}$`)

// ValidSignature reports whether header (Stripe-Signature) signs body with
// secret, at a time within SignatureTolerance of now.
func ValidSignature(body []byte, header, secret string, now time.Time) bool {
	var at int64 = -1
	var sums [][]byte
	for part := range strings.SplitSeq(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch key {
		case "t":
			t, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return false
			}
			at = t
		case "v1":
			if sum, err := hex.DecodeString(value); err == nil {
				sums = append(sums, sum)
			}
		}
	}
	if at < 0 || len(sums) == 0 {
		return false
	}
	if d := now.Sub(time.Unix(at, 0)); d > SignatureTolerance || d < -SignatureTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(at, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, sum := range sums {
		if hmac.Equal(sum, want) {
			return true
		}
	}
	return false
}

// Sign returns a Stripe-Signature header for body, as Stripe makes one:
// for tests, and the stand-in's events in development.
func Sign(body []byte, secret string, at time.Time) string {
	mac := hmac.New(sha256.New, []byte(secret))
	t := strconv.FormatInt(at.Unix(), 10)
	mac.Write([]byte(t + "."))
	mac.Write(body)
	return "t=" + t + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// event is the part of Stripe's event Writ reads.
type event struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Account string `json:"account"`
	// Created is when Stripe made the event, in seconds.
	Created int64 `json:"created"`
	Data    struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// Receive keeps an event from Stripe to be worked through. body is the
// request body as it arrived, signature its Stripe-Signature. Events of
// kinds Writ does not use, for accounts no workspace has, or sent twice
// are ignored.
func (s *Service) Receive(ctx context.Context, body []byte, signature string) error {
	if s.opts.WebhookSecret == "" {
		return ErrWebhookOff
	}
	if !ValidSignature(body, signature, s.opts.WebhookSecret, s.now()) {
		return ErrBadSignature
	}
	var e event
	if err := json.Unmarshal(body, &e); err != nil || !eventIDShape.MatchString(e.ID) || e.Type == "" || len(e.Data.Object) == 0 {
		return ErrBadWebhook
	}
	if !handledEvents[e.Type] || e.Account == "" {
		return nil
	}
	var found paymentsdb.FindPaymentAccountRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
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
