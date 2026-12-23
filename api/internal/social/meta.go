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
	// With facebookOnly it leaves the Instagram accounts out (decision 0099).
	Connect(ctx context.Context, code, redirectURI string, facebookOnly bool) ([]Grant, error)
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
	// Publish publishes a post and returns Meta's id for it. On a
	// Facebook Page: the text with its link, or the pictures (one photo,
	// or several in one post) with the text and the link as their
	// caption. On Instagram: the container Prepare made (post.Container).
	// ErrRejected means Meta refused it for good; ErrThrottled that Meta
	// did nothing; after any other error, whether it was published is
	// unknown. This is the one call that must happen at most once.
	Publish(ctx context.Context, to PostTarget, post OutgoingPost) (string, error)
	// Prepare is Instagram's first step (decision 0034): it makes the
	// media container for the post's pictures and caption (a carousel for
	// more than one) and returns its id. Nothing is published, so it may
	// be repeated: a container never published expires after 24 hours.
	Prepare(ctx context.Context, to PostTarget, post OutgoingPost) (string, error)
	// ContainerStatus says whether a container Prepare made can be
	// published yet.
	ContainerStatus(ctx context.Context, to PostTarget, container string) (ContainerState, error)
	// ReplyComment replies publicly to a comment, as the Page or account,
	// and returns Meta's id for the reply (decision 0035). ErrRejected
	// means Meta refused it for good; ErrThrottled that Meta did nothing;
	// after any other error, whether it was sent is unknown.
	ReplyComment(ctx context.Context, on CommentTarget, text string) (string, error)
	// HideComment hides a comment (hidden true) or shows it again. Doing
	// it twice changes nothing, so it may be tried again.
	HideComment(ctx context.Context, on CommentTarget, hidden bool) error
	// DeleteComment deletes a comment. A comment already gone counts as
	// deleted, so it may be tried again.
	DeleteComment(ctx context.Context, on CommentTarget) error
	// Conversations lists a Facebook Page's Messenger conversations, the
	// most recently active first, at most limit (decision 0039). Reading
	// changes nothing, so it may be tried again after any error.
	Conversations(ctx context.Context, page PageAccess, limit int) ([]Conversation, error)
	// ConversationMessages returns the most recent messages of one of
	// the Page's conversations, newest first, at most limit and never more
	// than MaxHistoryMessages: Meta gives the details of a conversation's
	// 20 most recent messages only.
	ConversationMessages(ctx context.Context, page PageAccess, conversationID string, limit int) ([]HistoryMessage, error)
}

// MaxHistoryMessages is the most messages of one conversation Meta gives
// the details of: its 20 most recent (decision 0039).
const MaxHistoryMessages = 20

// PageAccess is a Facebook Page and its token.
type PageAccess struct {
	// PageID is Meta's id for the Page.
	PageID string
	Token  string
}

// Conversation is one of a Page's Messenger conversations.
type Conversation struct {
	// ID is Meta's id for the conversation.
	ID string
	// UpdatedAt is when its last message was sent.
	UpdatedAt time.Time
	// Participants are who is in it, the Page among them, with their
	// names when Meta gives them.
	Participants []Participant
}

// Participant is someone in a conversation.
type Participant struct {
	ID   string
	Name string
}

// HistoryMessage is one message of a conversation, as Meta lists it.
type HistoryMessage struct {
	// ID is Meta's id for the message: the same as the webhook's mid.
	ID        string
	CreatedAt time.Time
	// FromID is who sent it: the Page, or the person.
	FromID string
	// ToIDs are who it was sent to.
	ToIDs []string
	Text  string
	// Attachments are the kinds of its attachments (image, video, file).
	Attachments []string
}

// CommentTarget is a comment on one of an account's posts, and the
// account's token (an Instagram account's is its Page's).
type CommentTarget struct {
	Platform Platform
	// AccountID is Meta's id for the Page or Instagram account.
	AccountID string
	// CommentID is Meta's id for the comment.
	CommentID string
	Token     string
}

// PostTarget is where a post goes: a Facebook Page or an Instagram
// account, and the token to use (an Instagram account's is its Page's).
type PostTarget struct {
	Platform Platform
	// AccountID is Meta's id for the Page or Instagram account.
	AccountID string
	Token     string
}

// OutgoingPost is what is published.
type OutgoingPost struct {
	Text string
	// Link is "" for none.
	Link     string
	Pictures []OutgoingPicture
	// Container is, for Instagram's Publish, the id Prepare returned.
	Container string
}

// OutgoingPicture is one of a post's pictures, as Meta fetches it.
type OutgoingPicture struct {
	// URL is a short-lived link to the JPEG (decision 0034), or "" when
	// the file store has no links (a folder, in development): only the
	// stand-in can publish those.
	URL string `json:"url,omitempty"`
	// AltText is "" for none.
	AltText string `json:"alt_text,omitempty"`
}

// ContainerState is where an Instagram media container is.
type ContainerState string

// The container states (Meta's status_code).
const (
	ContainerInProgress ContainerState = "IN_PROGRESS"
	ContainerFinished   ContainerState = "FINISHED"
	ContainerPublished  ContainerState = "PUBLISHED"
	ContainerExpired    ContainerState = "EXPIRED"
	ContainerError      ContainerState = "ERROR"
)

// caption is a post's text with its link at the end, for a post whose
// pictures leave no place for a link of its own.
func caption(text, link string) string {
	if link == "" {
		return text
	}
	return text + "\n\n" + link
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
//   - Publish writes each post to a file in Dir and returns a made-up id;
//     Prepare makes up an Instagram container, which is always ready.
//   - ReplyComment, HideComment and DeleteComment write what they did to
//     a file in Dir; a reply gets a made-up id.
//   - Conversations and ConversationMessages give every Page the same
//     three made-up conversations with fictional people, with ids made
//     from the Page's, so importing twice finds the same messages: one
//     whose person wrote an hour ago, and two older ones (decision 0039).
type StandIn struct {
	Dir string
}

// Connect returns a made-up Page and, unless facebookOnly, its Instagram
// account.
func (s StandIn) Connect(_ context.Context, code, _ string, facebookOnly bool) ([]Grant, error) {
	code = strings.TrimSpace(code)
	if code == "" || code == "rejected" {
		return nil, ErrRejected
	}
	sum := sha256.Sum256([]byte(code))
	n := binary.BigEndian.Uint64(sum[:8]) % 1_000_000_000_000
	short := hex.EncodeToString(sum[:2])
	pageID := strconv.FormatUint(100_000_000_000_000+n, 10)
	page := Grant{Platform: Facebook, ExternalID: pageID,
		Name: "Stand-in Page " + short, Token: "standin-page-" + hex.EncodeToString(sum[:16])}
	if facebookOnly {
		return []Grant{page}, nil
	}
	return []Grant{
		page,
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
	ID          string            `json:"id"`
	Platform    Platform          `json:"platform"`
	Account     string            `json:"account_id"`
	Text        string            `json:"text,omitempty"`
	Link        string            `json:"link,omitempty"`
	Pictures    []OutgoingPicture `json:"pictures,omitempty"`
	Container   string            `json:"container_id,omitempty"`
	PublishedAt time.Time         `json:"published_at"`
}

// Publish writes the post to a file in Dir. The text "rejected" is
// refused, for trying what happens then. On Instagram it publishes a
// container that Prepare made, as Meta does.
func (s StandIn) Publish(_ context.Context, to PostTarget, post OutgoingPost) (string, error) {
	if post.Text == "rejected" {
		return "", ErrRejected
	}
	if to.Platform == Instagram && !validMetaID(post.Container) {
		return "", ErrRejected
	}
	n, err := standInNumber()
	if err != nil {
		return "", err
	}
	id := to.AccountID + "_" + n
	if to.Platform == Instagram {
		id = "179" + n
	}
	return id, s.write("post-"+id, standInPost{
		ID: id, Platform: to.Platform, Account: to.AccountID, Text: post.Text, Link: post.Link, Pictures: post.Pictures,
		Container: post.Container, PublishedAt: time.Now().UTC(),
	})
}

// Prepare returns a made-up container for an Instagram post with
// pictures, and refuses one without, as Meta does.
func (StandIn) Prepare(_ context.Context, to PostTarget, post OutgoingPost) (string, error) {
	if to.Platform != Instagram || len(post.Pictures) == 0 || post.Text == "rejected" {
		return "", ErrRejected
	}
	n, err := standInNumber()
	if err != nil {
		return "", err
	}
	return "178" + n, nil
}

// ContainerStatus says every container is ready.
func (StandIn) ContainerStatus(_ context.Context, _ PostTarget, container string) (ContainerState, error) {
	if !validMetaID(container) {
		return "", ErrRejected
	}
	return ContainerFinished, nil
}

// standInNumber is a random number of at most fifteen digits, for ids.
func standInNumber() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return strconv.FormatUint(binary.BigEndian.Uint64(raw[:])%1_000_000_000_000_000, 10), nil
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

// standInComment is what StandIn writes for each reply to a comment, and
// each comment hidden, shown or deleted.
type standInComment struct {
	ID       string    `json:"id,omitempty"`
	Action   string    `json:"action"`
	Platform Platform  `json:"platform"`
	Account  string    `json:"account_id"`
	Comment  string    `json:"comment_id"`
	Text     string    `json:"text,omitempty"`
	At       time.Time `json:"at"`
}

// ReplyComment writes the reply to a file in Dir. The text "rejected" is
// refused, for trying what happens then.
func (s StandIn) ReplyComment(_ context.Context, on CommentTarget, text string) (string, error) {
	if text == "rejected" || !validCommentID(on.CommentID) {
		return "", ErrRejected
	}
	n, err := standInNumber()
	if err != nil {
		return "", err
	}
	id := "1" + n
	if on.Platform == Facebook {
		id = on.CommentID + n
		if i := strings.LastIndexByte(on.CommentID, '_'); i >= 0 {
			id = on.CommentID[:i] + "_1" + n
		}
	}
	return id, s.write("comment-"+id, standInComment{
		ID: id, Action: "reply", Platform: on.Platform, Account: on.AccountID, Comment: on.CommentID, Text: text,
		At: time.Now().UTC(),
	})
}

// HideComment writes what it did to a file in Dir.
func (s StandIn) HideComment(_ context.Context, on CommentTarget, hidden bool) error {
	if !validCommentID(on.CommentID) {
		return ErrRejected
	}
	action := "hide"
	if !hidden {
		action = "unhide"
	}
	return s.write(action+"-"+on.CommentID, standInComment{
		Action: action, Platform: on.Platform, Account: on.AccountID, Comment: on.CommentID, At: time.Now().UTC(),
	})
}

// DeleteComment writes what it did to a file in Dir.
func (s StandIn) DeleteComment(_ context.Context, on CommentTarget) error {
	if !validCommentID(on.CommentID) {
		return ErrRejected
	}
	return s.write("delete-"+on.CommentID, standInComment{
		Action: "delete", Platform: on.Platform, Account: on.AccountID, Comment: on.CommentID, At: time.Now().UTC(),
	})
}
