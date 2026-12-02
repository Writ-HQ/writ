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
