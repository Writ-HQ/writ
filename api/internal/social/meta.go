package social

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Meta is what Writ needs from Meta's Graph API. Graph is the client for
// the real API (decision 0029); StandIn stands in for it in development
// (decision 0024).
//
// Errors: ErrRejected means Meta refused for good. One that is also
// ErrWindowClosed is a reply Meta refused because the person's last
// message is too old; one that is also ErrNeedsReconnect means the token
// no longer works and the account must be connected again. ErrThrottled
// means Meta asked Writ to slow down and did nothing, so the call may be
// tried again later. After any other error, whether Meta did it is
// unknown.
type Meta interface {
	// Connect finishes signing in with Meta: it exchanges the code for the
	// Pages the person allowed, each with its Instagram account if it has
	// one, and their access tokens, and subscribes each Page to Writ's
	// webhook. ErrRejected means Meta refused the code.
	Connect(ctx context.Context, code, redirectURI string) ([]Grant, error)
	// Unsubscribe stops Meta sending Writ's webhook the messages of a
	// Facebook Page and of the Instagram account linked to it.
	// ErrRejected means Meta refused for good.
	Unsubscribe(ctx context.Context, pageID string) error
	// Send sends text from an account to someone who wrote to it, and
	// returns Meta's id for the message. ErrRejected means Meta refused
	// it for good; after any other error but ErrThrottled, whether it was
	// sent is unknown.
	Send(ctx context.Context, to Recipient, text string) (string, error)
	// Profile returns the name of someone who wrote to an account, or ""
	// if Meta does not say. ErrRejected means Meta will never say.
	Profile(ctx context.Context, of Recipient) (string, error)
	// Publish posts text, with link unless it is "", on a Facebook Page,
	// and returns Meta's id for the post. ErrRejected means Meta refused
	// it for good; after any other error but ErrThrottled, whether it was
	// published is unknown.
	Publish(ctx context.Context, page PageToken, text, link string) (string, error)
}

// PageToken is a Facebook Page and its access token.
type PageToken struct {
	// PageID is Meta's id for the Page.
	PageID string
	Token  string
}

// Grant is a Page or Instagram account someone allowed Writ to use.
type Grant struct {
	Platform   Platform
	ExternalID string
	Name       string
	Token      string
	// PageID is, for an Instagram account, Meta's id for the Facebook Page
	// it is linked to: it uses that Page's token, and the Page's webhook
	// subscription brings its messages. For a Page it is empty.
	PageID string
}

// Recipient is someone who wrote to an account, and the account's token.
type Recipient struct {
	Platform Platform
	// AccountID is Meta's id for the Page or Instagram account.
	AccountID string
	// ParticipantID is Meta's id for the person on that account.
	ParticipantID string
	Token         string
}

// Errors from Meta.
var (
	// ErrRejected is returned by Meta when Meta refuses something for good.
	ErrRejected = errors.New("social: Meta refused the request")
	// ErrNeedsReconnect: the access token was revoked or has expired, so
	// the account must be connected again. Always also ErrRejected.
	ErrNeedsReconnect = errors.New("social: the account must be connected again")
	// ErrThrottled: Meta asked Writ to slow down, and did nothing.
	ErrThrottled = errors.New("social: Meta asked Writ to slow down")
)

// StandIn stands in for Meta (decision 0024), for development and tests
// until Writ's Meta app is set up. It is for local development only: the
// files it writes hold what was sent.
//
//   - Connect accepts any code and returns one Facebook Page and its
//     Instagram account, whose ids and names are made from the code: the
//     same code gives the same Page, and a different code another.
//   - Unsubscribe does nothing.
//   - Send writes each message to a file in Dir and returns a made-up id.
//   - Profile returns no name.
//   - Publish writes each post to a file in Dir and returns a made-up id.
type StandIn struct {
	Dir string
}

// Connect returns a made-up Page and Instagram account.
func (s StandIn) Connect(_ context.Context, code, _ string) ([]Grant, error) {
	code = strings.TrimSpace(code)
	if code == "" || code == "rejected" {
		return nil, ErrRejected
	}
	sum := sha256.Sum256([]byte(code))
	n := binary.BigEndian.Uint64(sum[:8]) % 1_000_000_000_000
	short := hex.EncodeToString(sum[:2])
	pageID := strconv.FormatUint(100_000_000_000_000+n, 10)
	return []Grant{
		{Platform: Facebook, ExternalID: pageID,
			Name: "Stand-in Page " + short, Token: "standin-page-" + hex.EncodeToString(sum[:16])},
		{Platform: Instagram, ExternalID: strconv.FormatUint(17_800_000_000_000_000+n, 10),
			Name: "standin_" + short, Token: "standin-ig-" + hex.EncodeToString(sum[:16]), PageID: pageID},
	}, nil
}

// Unsubscribe does nothing: the stand-in has no webhook.
func (StandIn) Unsubscribe(context.Context, string) error { return nil }

// standInMessage is what StandIn writes for each message.
type standInMessage struct {
	ID        string    `json:"id"`
	Platform  Platform  `json:"platform"`
	Account   string    `json:"account_id"`
	Recipient string    `json:"recipient_id"`
	Text      string    `json:"text"`
	SentAt    time.Time `json:"sent_at"`
}

// Send writes the message to a file in Dir. The text "rejected" is
// refused, for trying what happens then.
func (s StandIn) Send(_ context.Context, to Recipient, text string) (string, error) {
	if text == "rejected" {
		return "", ErrRejected
	}
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := "m_standin_" + hex.EncodeToString(raw[:])
	return id, s.write(id, standInMessage{
		ID: id, Platform: to.Platform, Account: to.AccountID, Recipient: to.ParticipantID, Text: text, SentAt: time.Now().UTC(),
	})
}

// Profile returns no name.
func (StandIn) Profile(context.Context, Recipient) (string, error) { return "", nil }

// standInPost is what StandIn writes for each post.
type standInPost struct {
	ID          string    `json:"id"`
	Page        string    `json:"page_id"`
	Text        string    `json:"text"`
	Link        string    `json:"link,omitempty"`
	PublishedAt time.Time `json:"published_at"`
}

// Publish writes the post to a file in Dir. The text "rejected" is
// refused, for trying what happens then.
func (s StandIn) Publish(_ context.Context, page PageToken, text, link string) (string, error) {
	if text == "rejected" {
		return "", ErrRejected
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := page.PageID + "_" + strconv.FormatUint(binary.BigEndian.Uint64(raw[:])%1_000_000_000_000_000, 10)
	return id, s.write("post-"+id, standInPost{ID: id, Page: page.PageID, Text: text, Link: link, PublishedAt: time.Now().UTC()})
}

// write writes v as JSON to a file in Dir.
func (s StandIn) write(id string, v any) error {
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("social: making the stand-in's folder: %w", err)
	}
	name := time.Now().UTC().Format("20060102T150405") + "-" + id + ".json"
	if err := os.WriteFile(filepath.Join(s.Dir, name), body, 0o600); err != nil {
		return fmt.Errorf("social: writing to the stand-in's folder: %w", err)
	}
	return nil
}
