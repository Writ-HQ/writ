package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
)

// This file is Helcim's webhook on Writ's own account (decision 0087). No
// one is signed in. Helcim signs each notice as Standard Webhooks do:
// HMAC-SHA256 over "id.timestamp.body", keyed with the webhook's verifier
// token decoded from base64, sent in webhook-signature as a
// space-separated list of "v1,<base64>". A notice carries only a
// transaction's id; a job reads the rest from Helcim (TransactionWorker).

// webhookTolerance is how old, or how far ahead, a notice's timestamp may
// be.
const webhookTolerance = 5 * time.Minute

// rawBodyKey holds the webhook's body as it arrived.
type rawBodyKey struct{}

// WithRawBody keeps the webhook's body as it arrived, for its signature.
func WithRawBody(ctx context.Context, body []byte) context.Context {
	return context.WithValue(ctx, rawBodyKey{}, body)
}

// RawBody returns the body WithRawBody kept.
func RawBody(ctx context.Context) ([]byte, bool) {
	body, ok := ctx.Value(rawBodyKey{}).([]byte)
	return body, ok
}

// VerifierKey decodes a verifier token: base64, with or without Standard
// Webhooks' "whsec_" prefix. It returns nil for one that does not decode.
func VerifierKey(verifier string) []byte {
	verifier = strings.TrimPrefix(strings.TrimSpace(verifier), "whsec_")
	key, err := base64.StdEncoding.DecodeString(verifier)
	if err != nil || len(key) == 0 {
		return nil
	}
	return key
}

func webhookMAC(key []byte, id, timestamp string, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(body)
	return mac.Sum(nil)
}

// SignWebhook signs a notice as Helcim does, for tests.
func SignWebhook(verifier, id, timestamp string, body []byte) string {
	return "v1," + base64.StdEncoding.EncodeToString(webhookMAC(VerifierKey(verifier), id, timestamp, body))
}

// verifyWebhook checks the notice's signature and age.
func verifyWebhook(verifier, id, timestamp, signature string, body []byte, now time.Time) bool {
	key := VerifierKey(verifier)
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if key == nil || id == "" || err != nil {
		return false
	}
	if age := now.Sub(time.Unix(sent, 0)); age > webhookTolerance || age < -webhookTolerance {
		return false
	}
	want := webhookMAC(key, id, timestamp, body)
	for entry := range strings.FieldsSeq(signature) {
		_, sig, ok := strings.Cut(entry, ",")
		if !ok {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(sig)
		if err == nil && hmac.Equal(got, want) {
			return true
		}
	}
	return false
}

// Receive takes a notice from Helcim. body is the request body as it
// arrived. A card transaction queues a check of its customer's
// subscriptions; other notices, and transaction ids that are not
// Helcim's, are ignored.
func (s *Service) Receive(ctx context.Context, body []byte, id, timestamp, signature string) error {
	if s.opts.WebhookVerifier == "" {
		return ErrWebhookOff
	}
	if !verifyWebhook(s.opts.WebhookVerifier, id, timestamp, signature, body, s.now()) {
		return ErrBadSignature
	}
	var notice struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &notice); err != nil || notice.Type == "" {
		return ErrBadWebhook
	}
	if notice.Type != "cardTransaction" || !helcimIDShape.MatchString(notice.ID) {
		return nil
	}
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		_, err := s.inserter.InsertTx(ctx, tx, TransactionArgs{TransactionID: notice.ID}, nil)
		return err
	})
	return wrap("queueing a transaction's check", err)
}
