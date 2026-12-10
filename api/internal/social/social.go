// Package social is the social module (decision 0024): the Facebook Pages
// and Instagram accounts a tenant connects, and the inbox of conversations
// people start with them. Meta sends messages to a webhook; replies go
// back through Meta's API in the background.
//
// It owns social_accounts, social_threads, social_messages,
// social_comments, social_posts and social_media. Comments on the
// accounts' posts are in the inbox too (decision 0035): a thread of kind
// comments is one person's comments on one post.
package social

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Errors.
var (
	ErrNotFound      = errors.New("social: not found")
	ErrForbidden     = errors.New("social: not allowed")
	ErrInvalidCursor = errors.New("social: invalid cursor")
	// ErrOff: this server cannot connect accounts or send replies, as
	// Meta is not set up (META_APP_ID or SOCIAL_DIR, with
	// SOCIAL_TOKEN_KEY).
	ErrOff = errors.New("social: Meta is not set up on this server")
	// ErrMetaUnavailable: Meta could not be reached, or answered with an
	// error that may pass.
	ErrMetaUnavailable = errors.New("social: Meta is not answering")
	// ErrDisconnected: the account was disconnected, so nothing can be
	// sent from it.
	ErrDisconnected = errors.New("social: the account has been disconnected")
	// ErrWindowClosed: Meta allows replies only within ReplyWindow of the
	// person's last message.
	ErrWindowClosed = errors.New("social: the person's last message is too old to reply to")
	// ErrWebhookOff: this server takes no webhooks from Meta
	// (META_APP_SECRET, META_VERIFY_TOKEN).
	ErrWebhookOff = errors.New("social: Meta's webhook is not set up on this server")
	// ErrBadSignature: a webhook not signed with the app's secret, or a
	// check with the wrong verify token.
	ErrBadSignature = errors.New("social: the webhook is not from Meta")
	// ErrCommentUnavailable: the comment was removed, or is hidden on
	// Instagram, which refuses replies to hidden comments.
	ErrCommentUnavailable = errors.New("social: the comment cannot be replied to or changed")
)

// InvalidError is input that breaks a rule, naming the field. Required
// means the field is missing.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "social: " + e.Message }

func invalid(field, message string) error { return &InvalidError{Field: field, Message: message} }

// Limits.
const (
	// ReplyWindow is how long after a person's last message Meta allows
	// replies to them.
	ReplyWindow = 24 * time.Hour
	// MaxReplyRunes is the longest reply: Instagram's limit.
	MaxReplyRunes = 1000
	// maxTextRunes is the most of a message's text that is kept:
	// Messenger's limit.
	maxTextRunes = 2000
	// maxCommentRunes is the most of a comment's text that is kept:
	// Facebook's limit (Instagram's is lower).
	maxCommentRunes = 8000
	maxNameRunes    = 200
	maxAttachments  = 10
	DefaultPageSize = 25
	MaxPageSize     = 100
)

// Platform is where an account is.
type Platform string

// The platforms.
const (
	Facebook  Platform = "facebook"
	Instagram Platform = "instagram"
)

// AccountStatus is whether an account is connected.
type AccountStatus string

// The account statuses.
const (
	Connected    AccountStatus = "connected"
	Disconnected AccountStatus = "disconnected"
)

// ThreadStatus is where a conversation is in the team's work.
type ThreadStatus string

// The conversation statuses.
const (
	Open ThreadStatus = "open"
	Done ThreadStatus = "done"
)

// ThreadKind is what a thread holds.
type ThreadKind string

// The thread kinds.
const (
	// Messages is a conversation of direct messages.
	Messages ThreadKind = "messages"
	// Comments is one person's comments on one post.
	Comments ThreadKind = "comments"
)

// Moderation is a change to a person's comment on Meta.
type Moderation string

// The changes.
const (
	Hide   Moderation = "hide"
	Unhide Moderation = "unhide"
	Delete Moderation = "delete"
)

// Direction is who a message is from.
type Direction string

// The directions.
const (
	In  Direction = "in"
	Out Direction = "out"
)

// MessageStatus is where a message is.
type MessageStatus string

// The message statuses.
const (
	Received MessageStatus = "received"
	Queued   MessageStatus = "queued"
	Sending  MessageStatus = "sending"
	Sent     MessageStatus = "sent"
	Failed   MessageStatus = "failed"
)

// Failure is why a reply was not sent.
type Failure string

// The failures.
const (
	FailWindowClosed Failure = "window_closed"
	FailRejected     Failure = "rejected"
	FailDisconnected Failure = "disconnected"
	FailUnknown      Failure = "unknown"
	// FailReadOnly: a scheduled post fell due after the workspace's trial
	// had ended (decision 0064). Posts only.
	FailReadOnly Failure = "read_only"
)

// Account is a Facebook Page or Instagram account.
type Account struct {
	ID             uuid.UUID
	Platform       Platform
	ExternalID     string
	Name           string
	Status         AccountStatus
	ConnectedBy    uuid.UUID
	ConnectedAt    time.Time
	DisconnectedAt *time.Time
	// NeedsReconnectSince is when Meta first refused the account's token:
	// replies and posts through it fail until it is connected again. Nil
	// while the token works, and always for a disconnected account.
	NeedsReconnectSince *time.Time
	// History is where the import of a Facebook Page's earlier
	// conversations is (decision 0039); nil when none was asked for.
	History *HistoryState
	// HistoryImportedAt is when the import finished, if it is done.
	HistoryImportedAt *time.Time
	// HistoryConversations and HistoryMessages are what it brought in.
	HistoryConversations int
	HistoryMessages      int
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Taken is an account connected to another tenant.
type Taken struct {
	Platform   Platform
	ExternalID string
	Name       string
}

// Connection is what connecting did.
type Connection struct {
	Connected []Account
	Taken     []Taken
}

// LinkedPerson is the tenant's person a conversation is linked to. Deleted
// people have no names.
type LinkedPerson struct {
	ID        uuid.UUID
	FirstName string
	LastName  string
	Deleted   bool
}

// Thread is a conversation.
type Thread struct {
	ID          uuid.UUID
	AccountID   uuid.UUID
	AccountName string
	Platform    Platform
	Kind        ThreadKind
	// PostID is, for comments, Meta's id for the post; PostURL its
	// address on Facebook, when Meta gives it.
	PostID          *string
	PostURL         *string
	ParticipantName *string
	Person          *LinkedPerson
	Status          ThreadStatus
	Unread          bool
	Preview         *string
	LastMessageAt   time.Time
	ReplyUntil      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Teammate is who wrote a reply.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Message is one message in a conversation.
type Message struct {
	ID          uuid.UUID
	ThreadID    uuid.UUID
	Direction   Direction
	Text        *string
	Attachments []string
	Status      MessageStatus
	Failure     *Failure
	SentBy      *Teammate
	// AutoReply is set on an auto-reply (decision 0041), which no one on
	// the team wrote.
	AutoReply  *AutoReplyKind
	OccurredAt time.Time
	CreatedAt  time.Time
}

// Comment is one comment in a comment thread: the person's, or the
// Page's or account's.
type Comment struct {
	ID                uuid.UUID
	ThreadID          uuid.UUID
	Direction         Direction
	Text              *string
	ReplyTo           *uuid.UUID
	Status            MessageStatus
	Failure           *Failure
	SentBy            *Teammate
	Hidden            bool
	EditedAt          *time.Time
	RemovedAt         *time.Time
	Moderation        *Moderation
	ModerationFailure *Failure
	OccurredAt        time.Time
	CreatedAt         time.Time
}

// InboxSummary counts the open, unread threads on connected accounts.
type InboxSummary struct {
	Messages int
	Comments int
}

// Unread is the number beside Inbox: both kinds.
func (s InboxSummary) Unread() int { return s.Messages + s.Comments }

// ThreadPatch changes a conversation; nil fields stay as they are.
type ThreadPatch struct {
	Status   *ThreadStatus
	Unread   *bool
	PersonID *uuid.UUID
	// ClearPerson unlinks the conversation.
	ClearPerson bool
}

// ThreadFilter narrows the inbox.
type ThreadFilter struct {
	Status    *ThreadStatus
	AccountID *uuid.UUID
	PersonID  *uuid.UUID
	// Unread, when set, keeps only unread (true) or read (false) ones.
	Unread *bool
	// Kind, when set, keeps only conversations or only comment threads.
	Kind *ThreadKind
}

// DB is what the service needs from the database.
type DB interface {
	database.Beginner
}

// Options are what this server can do with Meta.
type Options struct {
	// Meta and Sealer connect accounts and send replies; with either nil,
	// connecting and replying are off (ErrOff).
	Meta   Meta
	Sealer *Sealer
	// AppSecret checks that webhooks come from Meta (META_APP_SECRET);
	// VerifyToken is what Meta's dashboard was told when the webhook was
	// set up (META_VERIFY_TOKEN). Empty, webhooks are off.
	AppSecret   string
	VerifyToken string
	// Files keeps the pictures for posts (decision 0034); nil refuses
	// uploads.
	Files files.Store
}

// Service implements the social module.
type Service struct {
	db       DB
	inserter jobs.Inserter
	opts     Options
}

// NewService returns a Service. inserter enqueues the jobs that send
// replies and find names.
func NewService(db DB, inserter jobs.Inserter, opts Options) *Service {
	return &Service{db: db, inserter: inserter, opts: opts}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

func (s *Service) metaOn() bool { return s.opts.Meta != nil && s.opts.Sealer != nil }

// wrap adds context to unexpected errors and leaves the module's own as
// they are.
func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	var invalidErr *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) ||
		errors.Is(err, ErrOff) || errors.Is(err, ErrMetaUnavailable) || errors.Is(err, ErrDisconnected) ||
		errors.Is(err, ErrWindowClosed) || errors.Is(err, ErrWebhookOff) || errors.Is(err, ErrBadSignature) ||
		errors.Is(err, ErrPostState) || errors.Is(err, ErrCommentUnavailable) || errors.As(err, &invalidErr) {
		return err
	}
	return fmt.Errorf("social: %s: %w", doing, err)
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// cleanText makes text from Meta storable: valid UTF-8, without NUL, at
// most maxTextRunes. Empty is nil.
func cleanText(s string) *string { return cleanTextTo(s, maxTextRunes) }

// cleanTextTo is cleanText with a limit of its own.
func cleanTextTo(s string, limit int) *string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\x00", "")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit])
	}
	return &s
}

// cleanName makes a name from Meta storable, or "" if nothing is left.
func cleanName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxNameRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxNameRunes]))
	}
	return s
}

// validMetaID reports whether s is the shape of Meta's ids for Pages,
// accounts and people.
func validMetaID(s string) bool {
	if s == "" || len(s) > 30 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// replyUntil is when Meta stops allowing replies, or nil if the person
// never wrote.
func replyUntil(lastInbound *time.Time) *time.Time {
	if lastInbound == nil {
		return nil
	}
	t := lastInbound.Add(ReplyWindow).UTC()
	return &t
}
