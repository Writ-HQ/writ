// Package stripehook reads Stripe's webhooks: it checks an event's
// signature and shape and carries the body as it arrived from
// httpserver.CaptureWebhookBody to the handler. Both of Writ's Stripe
// endpoints use it: the workspaces' connected accounts (package payments,
// decision 0057) and Writ's own billing (package billing, decision 0065).
package stripehook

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
)

// Tolerance is how old a signed event may be: Stripe's default.
const Tolerance = 5 * time.Minute

var (
	// ErrBadSignature is a body not signed with the endpoint's secret, or
	// signed too long ago.
	ErrBadSignature = errors.New("stripehook: the webhook is not from Stripe")
	// ErrBadEvent is a signed body that is not an event.
	ErrBadEvent = errors.New("stripehook: the webhook is not an event")
)

var eventIDShape = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,250}$`)

// Event is the part of Stripe's event Writ reads.
type Event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Account is set on events from connected accounts.
	Account string `json:"account"`
	// Created is when Stripe made the event, in seconds.
	Created int64 `json:"created"`
	Data    struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// Read checks that header (Stripe-Signature) signs body with secret at a
// time within Tolerance of now, and returns the event body holds.
func Read(body []byte, header, secret string, now time.Time) (Event, error) {
	if !ValidSignature(body, header, secret, now) {
		return Event{}, ErrBadSignature
	}
	var e Event
	if err := json.Unmarshal(body, &e); err != nil || !eventIDShape.MatchString(e.ID) || e.Type == "" || len(e.Data.Object) == 0 {
		return Event{}, ErrBadEvent
	}
	return e, nil
}

// ValidSignature reports whether header (Stripe-Signature) signs body with
// secret, at a time within Tolerance of now.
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
	if d := now.Sub(time.Unix(at, 0)); d > Tolerance || d < -Tolerance {
		return false
	}
	want := mac(body, secret, at)
	for _, sum := range sums {
		if hmac.Equal(sum, want) {
			return true
		}
	}
	return false
}

// Sign returns a Stripe-Signature header for body, as Stripe makes one:
// for tests, and the stand-ins' events in development.
func Sign(body []byte, secret string, at time.Time) string {
	return "t=" + strconv.FormatInt(at.Unix(), 10) + ",v1=" + hex.EncodeToString(mac(body, secret, at.Unix()))
}

func mac(body []byte, secret string, at int64) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(at, 10) + "."))
	m.Write(body)
	return m.Sum(nil)
}

type rawBodyKey struct{}

// WithRawBody returns ctx carrying a webhook's body as it arrived, which
// its signature is of.
func WithRawBody(ctx context.Context, body []byte) context.Context {
	return context.WithValue(ctx, rawBodyKey{}, body)
}

// RawBody returns the body WithRawBody put in ctx.
func RawBody(ctx context.Context) ([]byte, bool) {
	body, ok := ctx.Value(rawBodyKey{}).([]byte)
	return body, ok
}
