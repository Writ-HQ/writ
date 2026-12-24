package contacts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// The functions in this file are for package messaging, inside its own
// transaction for the tenant.

// OptOutOfEmail records that a person withdrew their consent to email
// themselves, at when, through an unsubscribe link or a complaint to the
// mail provider. Nobody on the team recorded it. A person merged into
// someone else is followed to the person kept; a deleted person is
// recorded too, in case they are restored. A person who has already
// opted out gets no new row, and neither does one who no longer exists.
// It reports whether a row was added.
func OptOutOfEmail(ctx context.Context, tx pgx.Tx, personID uuid.UUID, source ConsentSource, when time.Time) (bool, error) {
	if source != SourceUnsubscribeLink && source != SourceSpamComplaint && source != SourceMailchimp {
		return false, fmt.Errorf("contacts: %q is not a way to opt out by email", source)
	}
	q := contactsdb.New(tx)
	for hops := 0; ; hops++ {
		row, err := q.GetAnyPersonForUpdate(ctx, personID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !row.MergedInto.Valid {
			break
		}
		if hops == 10 {
			return false, fmt.Errorf("contacts: person %s is merged more than 10 deep", personID)
		}
		personID = row.MergedInto.UUID
	}
	now, err := consentOf(ctx, q, []uuid.UUID{personID})
	if err != nil {
		return false, err
	}
	if now[personID][ChannelEmail] == OptedOut {
		return false, nil
	}
	_, err = q.RecordConsent(ctx, contactsdb.RecordConsentParams{
		PersonID: personID, Channel: string(ChannelEmail), Status: string(OptedOut), Source: string(source),
		OccurredAt: when,
	})
	return err == nil, err
}

// Emailable is what a mailing needs to know of a person: no more than
// whether, where and in which language to email them.
type Emailable struct {
	ID uuid.UUID
	// FirstName is for greeting them; it may be "".
	FirstName string
	// Email is the person's first address, or "" when they have none.
	Email    string
	Language Language
	// Consent is their consent to email now.
	Consent ConsentStatus
}

// EachEmailable is EachPerson for mail: the same people, chosen by the
// same walk (the list listID, or everyone; never anyone deleted), batch
// at a time, but read lightly: two queries a batch beside the walk's own
// (first address, consent to email), instead of a whole Person's six.
// Counting a mailing's audience and sending it both use it.
func EachEmailable(ctx context.Context, tx pgx.Tx, listID uuid.UUID, batch int, fn func([]Emailable) error) error {
	return eachPersonRow(ctx, tx, listID, batch, func(q *contactsdb.Queries, rows []contactsdb.Person) error {
		out, err := emailable(ctx, q, rows)
		if err != nil {
			return err
		}
		return fn(out)
	})
}

// emailable reads what mail needs of the people in rows, in their order.
func emailable(ctx context.Context, q *contactsdb.Queries, rows []contactsdb.Person) ([]Emailable, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	emails, err := q.FirstEmailsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading addresses: %w", err)
	}
	first := make(map[uuid.UUID]string, len(emails))
	for _, e := range emails {
		first[e.PersonID] = e.Email
	}
	consent, err := q.CurrentConsentOn(ctx, contactsdb.CurrentConsentOnParams{PersonIds: ids, Channel: string(ChannelEmail)})
	if err != nil {
		return nil, fmt.Errorf("contacts: reading consent: %w", err)
	}
	status := make(map[uuid.UUID]ConsentStatus, len(consent))
	for _, c := range consent {
		status[c.PersonID] = ConsentStatus(c.Status)
	}
	out := make([]Emailable, len(rows))
	for i, row := range rows {
		c, ok := status[row.ID]
		if !ok {
			c = NotAsked
		}
		out[i] = Emailable{ID: row.ID, FirstName: row.FirstName, Email: first[row.ID], Language: languageOf(row.Language), Consent: c}
	}
	return out, nil
}

// EmailableByID is what mail needs of the people with the given ids who
// are live, in id order; anyone deleted or unknown is left out.
func EmailableByID(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]Emailable, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q := contactsdb.New(tx)
	rows, err := q.LivePeopleByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading people: %w", err)
	}
	return emailable(ctx, q, rows)
}

// BirthdaysOn is what mail needs of the live people whose value in the
// date field fieldID falls on day, whatever the year. In a year that is
// not a leap year, 29 February's birthdays are on 28 February. A field
// that is not a live date field is ErrNotFound.
func BirthdaysOn(ctx context.Context, tx pgx.Tx, fieldID uuid.UUID, day time.Time) ([]Emailable, error) {
	defs, err := FieldDefs(ctx, tx, []uuid.UUID{fieldID})
	if err != nil {
		return nil, err
	}
	if def, ok := defs[fieldID]; !ok || def.Kind != FieldDate {
		return nil, ErrNotFound
	}
	days := []string{day.Format("01-02")}
	if day.Month() == time.February && day.Day() == 28 && !isLeap(day.Year()) {
		days = append(days, "02-29")
	}
	q := contactsdb.New(tx)
	ids, err := q.PeopleWithDateOn(ctx, contactsdb.PeopleWithDateOnParams{FieldID: fieldID, Days: days})
	if err != nil {
		return nil, fmt.Errorf("contacts: finding birthdays: %w", err)
	}
	return EmailableByID(ctx, tx, ids)
}

func isLeap(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

// EmailsOf returns a live person's addresses, in their order, or none
// for anyone deleted or unknown. It is how one-to-one email (package
// mailboxes) checks that it writes to one of the person's own addresses.
func EmailsOf(ctx context.Context, tx pgx.Tx, personID uuid.UUID) ([]string, error) {
	q := contactsdb.New(tx)
	live, err := q.LivePeopleByID(ctx, []uuid.UUID{personID})
	if err != nil {
		return nil, fmt.Errorf("contacts: reading a person: %w", err)
	}
	if len(live) == 0 {
		return nil, nil
	}
	rows, err := q.ListEmailsOf(ctx, []uuid.UUID{personID})
	if err != nil {
		return nil, fmt.Errorf("contacts: reading addresses: %w", err)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Email
	}
	return out, nil
}

// OptedOutOfEmail says whether a person's latest word on email is no, for
// a module about to write to them.
func OptedOutOfEmail(ctx context.Context, tx pgx.Tx, personID uuid.UUID) (bool, error) {
	now, err := consentOf(ctx, contactsdb.New(tx), []uuid.UUID{personID})
	return now[personID][ChannelEmail] == OptedOut, err
}
