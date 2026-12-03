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
	if source != SourceUnsubscribeLink && source != SourceSpamComplaint {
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
		ids := make([]uuid.UUID, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		emails, err := q.FirstEmailsOf(ctx, ids)
		if err != nil {
			return fmt.Errorf("contacts: reading addresses: %w", err)
		}
		first := make(map[uuid.UUID]string, len(emails))
		for _, e := range emails {
			first[e.PersonID] = e.Email
		}
		consent, err := q.CurrentConsentOn(ctx, contactsdb.CurrentConsentOnParams{PersonIds: ids, Channel: string(ChannelEmail)})
		if err != nil {
			return fmt.Errorf("contacts: reading consent: %w", err)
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
			out[i] = Emailable{ID: row.ID, Email: first[row.ID], Language: languageOf(row.Language), Consent: c}
		}
		return fn(out)
	})
}
