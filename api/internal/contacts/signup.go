package contacts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// The functions in this file are for package forms (decision 0023),
// inside its own transaction for the tenant, where no user is acting.

// CheckSignup checks what a person typed into a public signup form, as
// CreatePerson would: names, language, the address and, if given, a phone
// number. Unlike CreatePerson, it requires a first name. The person returned is ready for AddFromSignup.
func CheckSignup(firstName, lastName, email, phone string, language Language) (CheckedPerson, error) {
	in := PersonInput{FirstName: firstName, LastName: lastName, Language: language, Emails: []string{email}}
	if phone != "" {
		in.Phones = []PhoneInput{{Number: phone}}
	}
	p, err := CheckPerson(in)
	var invalidErr *InvalidError
	if errors.As(err, &invalidErr) {
		// Named as the signup form names them, not as a person's lists.
		out := *invalidErr
		for _, rename := range [][2]string{{"emails[0]", "email"}, {"phones[0].number", "phone"}} {
			if strings.HasPrefix(out.Field, rename[0]) {
				out.Field = rename[1] + strings.TrimPrefix(out.Field, rename[0])
				out.Message = strings.ReplaceAll(out.Message, rename[0], rename[1])
			}
		}
		return p, &out
	}
	if err != nil {
		return p, err
	}
	// A form asks for a first name: the person's record needs one more
	// than an address to be of use to the team.
	if first, _ := p.Names(); first == "" {
		return CheckedPerson{}, required("first_name")
	}
	return p, nil
}

// Signup is a person who confirmed, by following the link sent to their
// address, that they want the tenant's email.
type Signup struct {
	Person CheckedPerson
	// Note goes in the consent history, such as the form's name.
	Note string
	// TagIDs are given to the person; tags since deleted are skipped.
	TagIDs []uuid.UUID
	At     time.Time
	// WithoutConsent records no consent: someone who asked for a place
	// on a volunteer shift without asking for the workspace's email
	// (decision 0063).
	WithoutConsent bool
	// Source is where the consent was given: SourceSignupForm when empty,
	// or SourceVolunteerShift.
	Source ConsentSource
}

// AddFromSignup adds the person who signed up, or finds them: the
// earliest added live person with the same address. A person found keeps
// everything they have; nothing typed into a public form replaces what the
// team knows. Either way, unless WithoutConsent, their opting in to email
// is recorded (source s.Source, signup_form by default, by no one on
// the team), and they get
// the tags. It returns
// the person and whether they were added.
func AddFromSignup(ctx context.Context, tx pgx.Tx, s Signup) (uuid.UUID, bool, error) {
	q := contactsdb.New(tx)
	p := s.Person
	if len(p.emails) != 1 {
		return uuid.Nil, false, errors.New("contacts: a signup has exactly one address")
	}
	personID, err := q.FindPersonByEmail(ctx, p.emails[0])
	created := false
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		row, err := q.CreatePerson(ctx, contactsdb.CreatePersonParams{
			FirstName: p.firstName, LastName: p.lastName, Language: languageParam(p.language),
		})
		if err != nil {
			return uuid.Nil, false, fmt.Errorf("contacts: adding a person who signed up: %w", err)
		}
		if err := addEmails(ctx, q, row.ID, p.emails); err != nil {
			return uuid.Nil, false, err
		}
		if err := addPhones(ctx, q, row.ID, p.phones); err != nil {
			return uuid.Nil, false, err
		}
		personID, created = row.ID, true
	case err != nil:
		return uuid.Nil, false, fmt.Errorf("contacts: finding a person who signed up: %w", err)
	}
	if !s.WithoutConsent {
		source := s.Source
		if source == "" {
			source = SourceSignupForm
		}
		var note *string
		if s.Note != "" {
			note = &s.Note
		}
		if _, err := q.RecordConsent(ctx, contactsdb.RecordConsentParams{
			PersonID: personID, Channel: string(ChannelEmail), Status: string(OptedIn), Source: string(source),
			Note: note, OccurredAt: s.At,
		}); err != nil {
			return uuid.Nil, false, fmt.Errorf("contacts: recording consent from a signup: %w", err)
		}
	}
	tags, err := CheckTags(ctx, tx, s.TagIDs)
	if err != nil {
		return uuid.Nil, false, err
	}
	for _, tag := range tags {
		if err := q.AddPersonTagIfMissing(ctx, contactsdb.AddPersonTagIfMissingParams{PersonID: personID, TagID: tag}); err != nil {
			return uuid.Nil, false, fmt.Errorf("contacts: tagging a person who signed up: %w", err)
		}
	}
	return personID, created, nil
}

// AddPayer finds the person who paid on a payment link (decisions 0057
// and 0088): the earliest added live person with the address, or a person
// added with the name and address the payer gave. Paying records no consent: the
// payer agreed to pay, not to be emailed. An address Writ would refuse
// links no one, and returns uuid.Nil.
func AddPayer(ctx context.Context, tx pgx.Tx, name, email string) (uuid.UUID, bool, error) {
	first, last, _ := strings.Cut(strings.TrimSpace(name), " ")
	p, err := CheckPerson(PersonInput{FirstName: first, LastName: strings.TrimSpace(last), Emails: []string{email}})
	var invalidErr *InvalidError
	if errors.As(err, &invalidErr) {
		// A name Writ would not keep is left out; the address alone will do.
		p, err = CheckPerson(PersonInput{Emails: []string{email}})
		if errors.As(err, &invalidErr) {
			return uuid.Nil, false, nil
		}
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	q := contactsdb.New(tx)
	personID, err := q.FindPersonByEmail(ctx, p.emails[0])
	if err == nil {
		return personID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("contacts: finding a payer: %w", err)
	}
	row, err := q.CreatePerson(ctx, contactsdb.CreatePersonParams{FirstName: p.firstName, LastName: p.lastName, Language: languageParam(p.language)})
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("contacts: adding a payer: %w", err)
	}
	if err := addEmails(ctx, q, row.ID, p.emails); err != nil {
		return uuid.Nil, false, err
	}
	return row.ID, true, nil
}
