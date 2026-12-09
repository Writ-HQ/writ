// Package contacts owns the people a tenant hears from and writes to: their
// names, languages, email addresses and phone numbers, the households
// they live in, and the tags the tenant puts on them (decision 0012). The
// web app calls them People.
//
// Everything this package stores, apart from ids, codes and timestamps, is
// personal data. It never goes into logs, audit events or error messages.
//
// Every query runs inside database.WithTenant, so row-level security
// confines it to the request's tenant. Who may do what comes from the
// permission table in package tenants.
package contacts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var (
	// ErrNotFound means the person, household or tag does not exist in
	// the tenant, or has been deleted.
	ErrNotFound = errors.New("contacts: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("contacts: not allowed")
	// ErrInvalidCursor means the pagination cursor was not one this
	// service issued.
	ErrInvalidCursor = errors.New("contacts: invalid cursor")
	// ErrTagNameTaken means the tenant already has a tag with that name,
	// ignoring case.
	ErrTagNameTaken = errors.New("contacts: a tag with that name exists")
	// ErrConflict means a concurrent change got there first; trying again
	// may succeed.
	ErrConflict = errors.New("contacts: conflicting change")
	// ErrFieldLabelTaken means the tenant already has a field with that
	// label, ignoring case.
	ErrFieldLabelTaken = errors.New("contacts: a field with that label exists")
	// ErrTooManyFields means the tenant has MaxFields fields already.
	ErrTooManyFields = errors.New("contacts: too many fields")
	// ErrOptionInUse means a choice being removed from a field is some
	// person's value.
	ErrOptionInUse = errors.New("contacts: the option is in use")
	// ErrListNameTaken means the tenant already has a list with that name,
	// ignoring case.
	ErrListNameTaken = errors.New("contacts: a list with that name exists")
	// ErrAlreadyLinked means the person is already linked to the
	// organisation.
	ErrAlreadyLinked = errors.New("contacts: the person is already linked to the organisation")
	// ErrAlreadyRelated means the same relationship between the two people
	// is already recorded, either way round.
	ErrAlreadyRelated = errors.New("contacts: the relationship is already recorded")
)

// InvalidError reports input that failed validation. Field is the name of
// the request field, with an index for list items ("emails[1]"); Required
// distinguishes a missing value from a bad one. Message never repeats the
// value, which is personal data.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "contacts: " + e.Message }

// Language is the language a person is written to in.
type Language string

// The languages. The zero value means not known.
const (
	LanguageUnknown Language = ""
	LanguageEnglish Language = "en"
	LanguageFrench  Language = "fr"
)

// PhoneKind says what a phone number is.
type PhoneKind string

// The kinds of phone number.
const (
	PhoneMobile PhoneKind = "mobile"
	PhoneHome   PhoneKind = "home"
	PhoneWork   PhoneKind = "work"
	PhoneOther  PhoneKind = "other"
)

// Phone is one phone number. Number is in E.164 form.
type Phone struct {
	Number string
	Kind   PhoneKind
}

// Address is a postal address. Optional parts are empty when absent.
type Address struct {
	Line1      string
	Line2      string
	City       string
	Region     string
	PostalCode string
	Country    string
}

// Household is one address and, from GetHousehold, who lives there.
type Household struct {
	ID        uuid.UUID
	Address   Address
	Members   []HouseholdMember
	CreatedAt time.Time
	UpdatedAt time.Time
}

// HouseholdMember is a person living in a household.
type HouseholdMember struct {
	ID        uuid.UUID
	FirstName string
	LastName  string
}

// TagRef is a tag as it appears on a person.
type TagRef struct {
	ID   uuid.UUID
	Name string
}

// Tag is one of the tenant's tags.
type Tag struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Person is someone the tenant hears from or writes to.
type Person struct {
	ID        uuid.UUID
	FirstName string
	LastName  string
	Language  Language
	// Emails and Phones are in order, the main one first.
	Emails []string
	Phones []Phone
	// Household is nil when not known. Its Members are not filled in.
	Household *Household
	// Tags are in name order.
	Tags []TagRef
	// Consent is their consent now, on every channel.
	Consent Consent
	// Fields are their values in the tenant's custom fields, by field;
	// fields with no value are left out.
	Fields map[uuid.UUID]any
	// Organisations are the organisations they are linked to, in name
	// order. Only EachPerson fills them in, for exports.
	Organisations []PersonOrganisation
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Limits on what one person may carry.
const (
	MaxEmails = 5
	MaxPhones = 5
	MaxTags   = 50
	// DefaultPageSize is how many items a list returns when the caller
	// does not say.
	DefaultPageSize = 25
	// MaxPageSize is the most a caller may ask for.
	MaxPageSize = 100
)

// DB is what the service needs from the database. *pgxpool.Pool
// implements it.
type DB interface {
	database.Beginner
}

// Service implements the contacts module.
type Service struct {
	db         DB
	erasureKey ErasureKey
	mergeHooks []MergeHook
	events     events.Publisher
}

// NewService returns a Service. db is the application pool; erasureKey
// checks a restore against the people erased on request (decision 0021).
// Without a key, restoring a person fails with ErrNoErasureKey.
func NewService(db DB, erasureKey ErasureKey) *Service {
	return &Service{db: db, erasureKey: erasureKey}
}

// WithEvents publishes what happens to people (decision 0059): added,
// changed, deleted, restored, merged, and changes of consent. Without it
// nothing is published.
func (s *Service) WithEvents(p events.Publisher) *Service {
	s.events = p
	return s
}

// publish publishes an event about one person, in the change's
// transaction.
func (s *Service) publish(ctx context.Context, tx pgx.Tx, t events.Type, personID uuid.UUID, data map[string]string) error {
	return events.Publish(ctx, s.events, tx, events.Event{Type: t, PersonID: personID, Data: data})
}

func (s *Service) publishMerged(ctx context.Context, tx pgx.Tx, keepID, mergedID uuid.UUID) error {
	return s.publish(ctx, tx, events.PersonMerged, keepID, map[string]string{"merged_person_id": mergedID.String()})
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// pageSize applies the default and the maximum to a requested page size.
func pageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return min(limit, MaxPageSize)
}
