// Package cases owns casework: a constituent's request to the office,
// tracked to the end (decision 0015). A case belongs to a person, may be
// filed under a topic and assigned to a member of the team, and keeps
// notes and a history of every change.
//
// Everything this package stores apart from ids, codes and dates is
// personal data. It never goes into logs, audit events or error messages.
// Every query runs inside database.WithTenant. People are read through
// package contacts and members' roles through package tenants, never from
// their tables.
package cases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var (
	// ErrNotFound means the case or topic does not exist in the tenant,
	// or has been deleted.
	ErrNotFound = errors.New("cases: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("cases: not allowed")
	// ErrInvalidCursor means the pagination cursor was not one this
	// service issued.
	ErrInvalidCursor = errors.New("cases: invalid cursor")
	// ErrTopicNameTaken means the tenant already has a topic with that
	// name, ignoring case.
	ErrTopicNameTaken = errors.New("cases: a topic with that name exists")
	// ErrNotReady means a document cannot be opened: its malware scan has
	// not passed.
	ErrNotReady = errors.New("cases: the document has not passed its scan")
	// ErrNoFiles means the server has no file store for documents.
	ErrNoFiles = errors.New("cases: no file store for documents")
)

// InvalidError reports input that failed validation. Message never
// repeats the value, which may be personal data.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "cases: " + e.Message }

func invalid(field, format string, args ...any) *InvalidError {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

func required(field string) *InvalidError {
	return &InvalidError{Field: field, Required: true, Message: field + " is required."}
}

// Status is where a case stands.
type Status string

// The statuses. Waiting means waiting on the agency or the person.
const (
	StatusOpen    Status = "open"
	StatusWaiting Status = "waiting"
	StatusClosed  Status = "closed"
)

// ConsentToAct is the person's permission for the office to act for them.
type ConsentToAct string

// The kinds of permission. Signing it in Writ comes later (PRD phase 3).
const (
	ConsentNone    ConsentToAct = "none"
	ConsentVerbal  ConsentToAct = "verbal"
	ConsentWritten ConsentToAct = "written"
)

// QuietDays is how long a case that is not closed may go with nothing
// happening on it before it needs attention.
const QuietDays = 14

// Limits.
const (
	DefaultPageSize   = 25
	MaxPageSize       = 100
	maxSummaryRunes   = 200
	maxAgencyRunes    = 100
	maxContactRunes   = 200
	maxReferenceRunes = 100
	maxNoteRunes      = 10000
	maxTopicRunes     = 60
)

// Teammate is a member of the team as a case shows them.
type Teammate struct {
	ID uuid.UUID
	// DisplayName is empty for someone no longer on the team.
	DisplayName string
}

// CasePerson is the person a case is for. Deleted means their record has
// been deleted; their names are then not shown.
type CasePerson struct {
	ID        uuid.UUID
	FirstName string
	LastName  string
	Deleted   bool
}

// TopicRef is a topic as a case shows it, even one since deleted.
type TopicRef struct {
	ID   uuid.UUID
	Name string
}

// Topic is one of the tenant's case topics.
type Topic struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Case is one case. Dates (DueOn, ConsentToActOn) are days, at midnight
// UTC.
type Case struct {
	ID              uuid.UUID
	Number          int64
	Person          CasePerson
	Topic           *TopicRef
	Summary         string
	Status          Status
	Assignee        *Teammate
	DueOn           *time.Time
	Agency          string
	AgencyContact   string
	AgencyReference string
	ConsentToAct    ConsentToAct
	ConsentToActOn  *time.Time
	ClosedAt        *time.Time
	LastActivityAt  time.Time
	// NeedsAttention: not closed, and overdue or quiet for QuietDays.
	NeedsAttention bool
	CreatedBy      *Teammate
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Note is a note on a case.
type Note struct {
	ID        uuid.UUID
	Body      string
	Author    *Teammate
	CreatedAt time.Time
}

// Change is a field's value before and after a change, as JSON values.
type Change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// Event is one entry in a case's history.
type Event struct {
	ID        uuid.UUID
	Action    string
	Actor     *Teammate
	Changes   map[string]Change
	CreatedAt time.Time
}

// DB is what the service needs from the database. *pgxpool.Pool
// implements it.
type DB interface {
	database.Beginner
}

// Service implements the cases module.
type Service struct {
	db  DB
	now func() time.Time
	// files keeps documents; nil when the server has no file store.
	files files.Store
	// scanning is whether a malware scan reports on each document
	// (decision 0036): true with S3, false with a folder in development.
	scanning bool
	// inboundDomain is where forwarded email is received (decision
	// 0037); "" when this server receives none.
	inboundDomain string
	// events publishes cases opened, changed and closed (decision 0059).
	events events.Publisher
	// onChange runs when a note is added, the case changes or an email
	// is filed on it (decision 0098).
	onChange ChangeHook
}

// ChangeHook runs in the transaction of a change to a case: a note
// added, a field changed, an email filed. Ids only.
type ChangeHook func(ctx context.Context, tx pgx.Tx, tenantID, caseID uuid.UUID) error

// WithChangeHook runs hook in the transaction of every change to a case
// that the case agent should look at (decision 0098).
func (s *Service) WithChangeHook(hook ChangeHook) *Service {
	s.onChange = hook
	return s
}

func (s *Service) changed(ctx context.Context, tx pgx.Tx, tenantID, caseID uuid.UUID) error {
	if s.onChange == nil {
		return nil
	}
	return s.onChange(ctx, tx, tenantID, caseID)
}

// WithEvents publishes cases opened, changed and closed (decision 0059).
func (s *Service) WithEvents(p events.Publisher) *Service {
	s.events = p
	return s
}

// publish publishes an event about a case, in the change's transaction.
func (s *Service) publish(ctx context.Context, tx pgx.Tx, t events.Type, row casesdb.Case) error {
	return events.Publish(ctx, s.events, tx, events.Event{Type: t, PersonID: row.PersonID, Data: map[string]string{"case_id": row.ID.String()}})
}

// WithFiles gives the service a file store for documents. scanning says
// whether a malware scan will report on each one: new documents then wait
// for it, and are otherwise unscanned.
func (s *Service) WithFiles(store files.Store, scanning bool) *Service {
	s.files, s.scanning = store, scanning
	return s
}

// NewService returns a Service. db is the application pool.
func NewService(db DB) *Service {
	return NewServiceWithClock(db, time.Now)
}

// NewServiceWithClock is NewService with the clock it reads the time from:
// what "today" is on each tenant's clock. Tests use it to stand on a chosen
// day, such as one when the clocks change.
func NewServiceWithClock(db DB, now func() time.Time) *Service {
	return &Service{db: db, now: now}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

func pageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return min(limit, MaxPageSize)
}

// cleanText trims spaces and checks the length in characters and that the
// text is valid UTF-8. Newlines and tabs are allowed only when multiline.
func cleanText(field, value string, minRunes, maxRunes int, multiline bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" && minRunes > 0 {
		return "", required(field)
	}
	bad := func(r rune) bool {
		lineBreak := r == '\n' || r == '\r' || r == '\t'
		return unicode.IsControl(r) && (!multiline || !lineBreak)
	}
	if !utf8.ValidString(value) || strings.ContainsFunc(value, bad) {
		return "", invalid(field, "%s contains characters that are not allowed.", field)
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return "", invalid(field, "%s must be at most %d characters.", field, maxRunes)
	}
	return value, nil
}

// day returns t's date at midnight UTC.
func day(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// needsAttention is the rule ListCases and CountCasesNeedingAttention
// apply in SQL, for one case. today is the date on the tenant's clock.
func needsAttention(status Status, dueOn *time.Time, lastActivity, now, today time.Time) bool {
	if status == StatusClosed {
		return false
	}
	if dueOn != nil && day(*dueOn).Before(day(today)) {
		return true
	}
	return lastActivity.Before(now.AddDate(0, 0, -QuietDays))
}
