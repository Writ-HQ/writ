package contacts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Channel is a way of reaching a person.
type Channel string

// The channels, in the order they are shown.
const (
	ChannelEmail Channel = "email"
	ChannelSMS   Channel = "sms"
	ChannelPhone Channel = "phone"
	ChannelMail  Channel = "mail"
)

// Channels lists every channel.
var Channels = []Channel{ChannelEmail, ChannelSMS, ChannelPhone, ChannelMail}

// ConsentStatus is a person's consent on one channel.
type ConsentStatus string

// The statuses. NotAsked is what a person has on a channel with no
// history.
const (
	OptedIn  ConsentStatus = "opted_in"
	OptedOut ConsentStatus = "opted_out"
	NotAsked ConsentStatus = "not_asked"
)

// ConsentSource says how a change of consent was given.
type ConsentSource string

// The sources.
const (
	SourceSignupForm      ConsentSource = "signup_form"
	SourceInPerson        ConsentSource = "in_person"
	SourcePhoneCall       ConsentSource = "phone_call"
	SourceEmail           ConsentSource = "email"
	SourceLetter          ConsentSource = "letter"
	SourceImport          ConsentSource = "import"
	SourceUnsubscribeLink ConsentSource = "unsubscribe_link"
	SourceSpamComplaint   ConsentSource = "spam_complaint"
	// SourceVolunteerShift is ticking "keep me informed" on a volunteer
	// shift's page (decision 0063).
	SourceVolunteerShift ConsentSource = "volunteer_shift"
	// SourcePetition is ticking "keep me informed" on a petition's page
	// (decision 0068).
	SourcePetition ConsentSource = "petition"
	// SourceEvent is ticking "keep me informed" on an event's page
	// (decision 0071).
	SourceEvent ConsentSource = "event"
	// SourceMailchimp is consent read from an audience exported from
	// Mailchimp, with Mailchimp's time (decision 0092).
	SourceMailchimp ConsentSource = "mailchimp"
	SourceOther     ConsentSource = "other"
)

// sourcesStaffMayRecord are the sources a member of the team may give.
// An unsubscribe link, a complaint to the mail provider, an import and a
// volunteer shift's page record their own changes.
var sourcesStaffMayRecord = map[ConsentSource]bool{
	SourceSignupForm: true, SourceInPerson: true, SourcePhoneCall: true, SourceEmail: true,
	SourceLetter: true, SourceOther: true,
}

// Consent is a person's consent now, on every channel.
type Consent map[Channel]ConsentStatus

// ConsentInput is a change of consent as a member of the team records it.
type ConsentInput struct {
	Channel Channel
	Status  ConsentStatus
	Source  ConsentSource
	// Note is optional: what the person said, or where the form is.
	Note string
	// OccurredAt is when the person gave or withdrew consent; nil means
	// now. It may not be in the future.
	OccurredAt *time.Time
}

// ConsentChange is one row of a person's consent history.
type ConsentChange struct {
	ID         uuid.UUID
	Channel    Channel
	Status     ConsentStatus
	Source     ConsentSource
	Note       string
	OccurredAt time.Time
	// RecordedBy is the member who recorded it, or zero when the person
	// did it themselves. RecordedByName may be empty, for someone no
	// longer on the team.
	RecordedBy     uuid.UUID
	RecordedByName string
	CreatedAt      time.Time
}

const (
	maxConsentNoteRunes = 500
	// How far ahead of the server's clock an occurred_at may be, for
	// clocks that disagree a little.
	consentClockSkew = time.Minute
)

// RecordConsent records a change of a person's consent on one channel.
// The history is append-only: nothing recorded is ever changed.
func (s *Service) RecordConsent(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, in ConsentInput) (ConsentChange, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return ConsentChange{}, err
	}
	in, err := validConsent(in, time.Now())
	if err != nil {
		return ConsentChange{}, err
	}
	var out ConsentChange
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPersonForUpdate(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.RecordConsent(ctx, contactsdb.RecordConsentParams{
			PersonID: personID, Channel: string(in.Channel), Status: string(in.Status), Source: string(in.Source),
			Note: optional(in.Note), OccurredAt: *in.OccurredAt,
			RecordedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.ConsentChanged, personID, map[string]string{"channel": string(in.Channel)}); err != nil {
			return err
		}
		changes, err := toConsentChanges(ctx, tx, []contactsdb.ConsentEvent{row})
		if err != nil {
			return err
		}
		out = changes[0]
		return nil
	})
	if err != nil {
		return ConsentChange{}, wrap("recording consent", err)
	}
	return out, nil
}

// ConsentHistory returns one page of a person's changes of consent,
// newest first, and the cursor for the next page, "" on the last.
func (s *Service) ConsentHistory(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, cursor string, limit int) ([]ConsentChange, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []ConsentChange
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPerson(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListConsentHistory(ctx, contactsdb.ListConsentHistoryParams{
			PersonID: personID, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toConsentChanges(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("reading consent history", err)
	}
	return out, next, nil
}

func validConsent(in ConsentInput, now time.Time) (ConsentInput, error) {
	switch in.Channel {
	case "":
		return ConsentInput{}, required("channel")
	case ChannelEmail, ChannelSMS, ChannelPhone, ChannelMail:
	default:
		return ConsentInput{}, invalid("channel", "channel must be email, sms, phone or mail.")
	}
	switch in.Status {
	case "":
		return ConsentInput{}, required("status")
	case OptedIn, OptedOut, NotAsked:
	default:
		return ConsentInput{}, invalid("status", "status must be opted_in, opted_out or not_asked.")
	}
	if in.Source == "" {
		return ConsentInput{}, required("source")
	}
	if !sourcesStaffMayRecord[in.Source] {
		return ConsentInput{}, invalid("source",
			"source must be signup_form, in_person, phone_call, email, letter or other.")
	}
	note, err := cleanText("note", in.Note, 0, maxConsentNoteRunes)
	if err != nil {
		return ConsentInput{}, err
	}
	in.Note = note
	if in.OccurredAt == nil {
		in.OccurredAt = &now
	} else if in.OccurredAt.After(now.Add(consentClockSkew)) {
		return ConsentInput{}, invalid("occurred_at", "occurred_at cannot be in the future.")
	}
	return in, nil
}

// consentOf returns each person's consent now, every channel filled in.
func consentOf(ctx context.Context, q *contactsdb.Queries, ids []uuid.UUID) (map[uuid.UUID]Consent, error) {
	rows, err := q.CurrentConsentOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Consent, len(ids))
	for _, id := range ids {
		c := make(Consent, len(Channels))
		for _, ch := range Channels {
			c[ch] = NotAsked
		}
		out[id] = c
	}
	for _, row := range rows {
		out[row.PersonID][Channel(row.Channel)] = ConsentStatus(row.Status)
	}
	return out, nil
}

func toConsentChanges(ctx context.Context, tx pgx.Tx, rows []contactsdb.ConsentEvent) ([]ConsentChange, error) {
	var ids []uuid.UUID
	for _, row := range rows {
		if row.RecordedBy.Valid {
			ids = append(ids, row.RecordedBy.UUID)
		}
	}
	people, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ConsentChange, len(rows))
	for i, row := range rows {
		out[i] = ConsentChange{
			ID: row.ID, Channel: Channel(row.Channel), Status: ConsentStatus(row.Status), Source: ConsentSource(row.Source),
			Note: deref(row.Note), OccurredAt: row.OccurredAt, CreatedAt: row.CreatedAt,
		}
		if row.RecordedBy.Valid {
			out[i].RecordedBy = row.RecordedBy.UUID
			out[i].RecordedByName = people[row.RecordedBy.UUID].DisplayName
		}
	}
	return out, nil
}
