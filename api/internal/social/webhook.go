package social

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// This file is Meta's webhook: the check Meta makes when the webhook is
// set up, and the messages it sends (comments are in
// webhook_comments.go). No one is signed in; a message names
// a Page or account, which finds the tenant through a database function
// (migration 00026), and is recorded inside that tenant as Writ itself
// (database.WithSystem).

// MaxWebhookBytes is the largest webhook body taken.
const MaxWebhookBytes = 1 << 20

type rawBodyKey struct{}

// WithRawBody returns ctx carrying a webhook's body as it arrived, which
// its signature is of. The HTTP server puts it there before the body is
// decoded.
func WithRawBody(ctx context.Context, body []byte) context.Context {
	return context.WithValue(ctx, rawBodyKey{}, body)
}

// RawBody returns the body WithRawBody put in ctx.
func RawBody(ctx context.Context) ([]byte, bool) {
	body, ok := ctx.Value(rawBodyKey{}).([]byte)
	return body, ok
}

// Verify answers Meta's check of the webhook: the challenge, if the mode
// and verify token are right.
func (s *Service) Verify(mode, verifyToken, challenge string) (string, error) {
	if s.opts.VerifyToken == "" || s.opts.AppSecret == "" {
		return "", ErrWebhookOff
	}
	if mode != "subscribe" || subtle.ConstantTimeCompare([]byte(verifyToken), []byte(s.opts.VerifyToken)) != 1 {
		return "", ErrBadSignature
	}
	return challenge, nil
}

// validSignature reports whether signature (X-Hub-Signature-256) is the
// body's, made with secret.
func validSignature(body []byte, signature, secret string) bool {
	hexSum, ok := strings.CutPrefix(signature, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(hexSum)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// webhook is the part of what Meta sends that Writ uses.
type webhook struct {
	Object string `json:"object"`
	Entry  []struct {
		ID        string  `json:"id"`
		Messaging []event `json:"messaging"`
		// Standby holds the messages of conversations another app (such
		// as Meta's own inbox) is answering under Meta's conversation
		// routing: the same shape, and the team should see them too.
		Standby []event `json:"standby"`
		// Changes holds the Page's feed (comments among it) and the
		// Instagram account's comments (decision 0035).
		Changes []change `json:"changes"`
	} `json:"entry"`
}

type event struct {
	Sender struct {
		ID string `json:"id"`
	} `json:"sender"`
	Recipient struct {
		ID string `json:"id"`
	} `json:"recipient"`
	// Timestamp is in milliseconds.
	Timestamp int64 `json:"timestamp"`
	Message   *struct {
		Mid         string `json:"mid"`
		Text        string `json:"text"`
		IsEcho      bool   `json:"is_echo"`
		IsDeleted   bool   `json:"is_deleted"`
		Attachments []struct {
			Type string `json:"type"`
		} `json:"attachments"`
	} `json:"message"`
}

// Receive records the messages and comments in a webhook from Meta. body
// is the request body as it arrived and signature its
// X-Hub-Signature-256. Those for accounts no tenant has connected, and
// anything else, are ignored. Recording one twice changes nothing, so
// Meta may send it again. Nothing here calls Meta: what Writ keeps is in
// the payload.
func (s *Service) Receive(ctx context.Context, body []byte, signature string) error {
	if s.opts.AppSecret == "" || s.opts.VerifyToken == "" {
		return ErrWebhookOff
	}
	if !validSignature(body, signature, s.opts.AppSecret) {
		return ErrBadSignature
	}
	var w webhook
	if err := json.Unmarshal(body, &w); err != nil {
		return invalid("body", "The body is not a webhook from Meta.")
	}
	var platform Platform
	switch w.Object {
	case "page":
		platform = Facebook
	case "instagram":
		platform = Instagram
	default:
		return nil
	}
	for _, entry := range w.Entry {
		events := slices.Concat(entry.Messaging, entry.Standby)
		comments := commentEvents(platform, entry.Changes)
		if !validMetaID(entry.ID) || len(events)+len(comments) == 0 {
			continue
		}
		if err := s.receiveEntry(ctx, platform, entry.ID, events, comments); err != nil {
			return wrap("recording messages", err)
		}
	}
	return nil
}

// receiveEntry records one account's messages and comments, in its
// tenant.
func (s *Service) receiveEntry(ctx context.Context, platform Platform, accountExternalID string, events []event,
	comments []commentEvent) error {
	var found socialdb.FindAccountRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = socialdb.New(tx).FindAccount(ctx, socialdb.FindAccountParams{
			Platform: string(platform), ExternalID: accountExternalID,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		for _, ev := range events {
			if err := s.record(ctx, tx, found, accountExternalID, ev); err != nil {
				return err
			}
		}
		for _, c := range comments {
			if err := recordComment(ctx, tx, found, accountExternalID, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// record records one message.
func (s *Service) record(ctx context.Context, tx pgx.Tx, account socialdb.FindAccountRow, accountExternalID string, ev event) error {
	msg := ev.Message
	if msg == nil || msg.Mid == "" || len(msg.Mid) > 300 {
		return nil
	}
	q := socialdb.New(tx)
	// On an echo (a message the account sent), the account is the sender.
	participant := ev.Sender.ID
	if msg.IsEcho {
		if ev.Sender.ID != accountExternalID {
			return nil
		}
		participant = ev.Recipient.ID
	} else if ev.Recipient.ID != accountExternalID {
		return nil
	}
	if !validMetaID(participant) {
		return nil
	}
	if msg.IsDeleted {
		// The person took the message back (Instagram): Writ forgets it.
		_, err := q.ForgetUnsent(ctx, socialdb.ForgetUnsentParams{AccountID: account.AccountID, ExternalID: &msg.Mid})
		return err
	}
	at := time.Now()
	if ev.Timestamp > 0 {
		at = time.UnixMilli(ev.Timestamp)
	}
	text := cleanText(msg.Text)
	kinds := attachmentKinds(len(msg.Attachments), func(i int) string { return msg.Attachments[i].Type })
	if text == nil && len(kinds) == 0 {
		kinds = []string{"unsupported"}
	}
	threadID, started, err := startThread(ctx, q, account.AccountID, participant, at)
	if err != nil {
		return err
	}
	if msg.IsEcho {
		if text != nil {
			// The echo of a reply sent through Writ, before the worker
			// has recorded Meta's id for it.
			_, err := q.MatchEcho(ctx, socialdb.MatchEchoParams{
				ExternalID: msg.Mid, ThreadID: threadID, Text: *text, AccountID: account.AccountID,
			})
			if err == nil {
				return q.NoteOutbound(ctx, socialdb.NoteOutboundParams{ID: threadID, At: at})
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		added, err := addReceived(ctx, q, threadID, account.AccountID, Out, Sent, msg.Mid, text, kinds, at)
		if err != nil || !added {
			return err
		}
		if err := q.NoteOutbound(ctx, socialdb.NoteOutboundParams{ID: threadID, At: at}); err != nil {
			return err
		}
	} else {
		added, err := addReceived(ctx, q, threadID, account.AccountID, In, Received, msg.Mid, text, kinds, at)
		if err != nil || !added {
			return err
		}
		if err := q.NoteInbound(ctx, socialdb.NoteInboundParams{ID: threadID, At: at}); err != nil {
			return err
		}
		if err := s.autoReply(ctx, tx, account, threadID, started, at); err != nil {
			return err
		}
	}
	if !started {
		return nil
	}
	_, err = s.inserter.InsertTx(ctx, tx, ProfileArgs{TenantID: account.TenantID, ThreadID: threadID}, nil)
	return err
}

// startThread returns the conversation with participant, making it if
// there is none. started says it was made.
func startThread(ctx context.Context, q *socialdb.Queries, accountID uuid.UUID, participant string, at time.Time) (uuid.UUID, bool, error) {
	id, err := q.StartThread(ctx, socialdb.StartThreadParams{AccountID: accountID, ParticipantID: participant, At: at})
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, err
	}
	row, err := q.FindThreadForUpdate(ctx, socialdb.FindThreadForUpdateParams{AccountID: accountID, ParticipantID: participant})
	return row.ID, false, err
}

// addReceived records a message from Meta; added is false if it was
// recorded before.
func addReceived(ctx context.Context, q *socialdb.Queries, threadID, accountID uuid.UUID, d Direction, st MessageStatus,
	mid string, text *string, kinds []string, at time.Time) (bool, error) {
	_, err := q.AddReceived(ctx, socialdb.AddReceivedParams{
		ThreadID: threadID, AccountID: accountID, Direction: string(d), ExternalID: &mid, Text: text,
		Attachments: kinds, Status: string(st), OccurredAt: at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

var attachmentKind = regexp.MustCompile(`^[a-z_]{1,30}$`)

// attachmentKinds returns the kinds of up to maxAttachments attachments;
// one Writ does not know the shape of is "file".
func attachmentKinds(n int, kind func(int) string) []string {
	out := make([]string, 0, min(n, maxAttachments))
	for i := 0; i < n && len(out) < maxAttachments; i++ {
		k := kind(i)
		if !attachmentKind.MatchString(k) {
			k = "file"
		}
		out = append(out, k)
	}
	return out
}
