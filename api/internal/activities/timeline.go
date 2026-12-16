package activities

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/activities/activitiesdb"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Timeline returns up to limit of a person's live activities, newest
// first, before (beforeAt, beforeID) when beforeAt is not nil, read
// inside tx (from database.WithTenant), for the person's timeline
// (decision 0054). The caller checks that the person is live and that the
// role may see them.
func Timeline(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]Activity, error) {
	rows, err := activitiesdb.New(tx).ListTimeline(ctx, activitiesdb.ListTimelineParams{
		PersonID: personID, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	return toActivities(ctx, tx, user, m, rows)
}

// TimelineAt returns when a live activity of the person happened; ok is
// false when there is none.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = activitiesdb.New(tx).TimelineAt(ctx, activitiesdb.TimelineAtParams{ID: id, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// MovePersonActivities moves every activity of one person to another,
// inside tx, when the contacts module merges the two (a
// contacts.MergeHook).
func MovePersonActivities(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	_, err := activitiesdb.New(tx).MovePersonActivities(ctx, activitiesdb.MovePersonActivitiesParams{FromPerson: from, ToPerson: to})
	return err
}

// PurgeActivitiesOf deletes for good every activity of the people. Only
// the purge tool calls it, inside database.WithPurge.
func PurgeActivitiesOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return activitiesdb.New(tx).PurgeActivitiesOf(ctx, personIDs)
}

// PurgeDeletedActivities deletes for good the activities deleted before a
// time. Only the purge tool calls it, inside database.WithPurge.
func PurgeDeletedActivities(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	return activitiesdb.New(tx).PurgeActivitiesDeletedBefore(ctx, &before)
}

// RecordEmailTx logs an email someone sent a person from their own
// mailbox (package mailboxes) as an email activity, in that send's
// transaction: the subject as its summary, the text as its details, sent
// at at by userID. It returns the activity's id. The subject is one line
// of at most MaxSummaryRunes characters, as sending checked.
func RecordEmailTx(ctx context.Context, tx pgx.Tx, personID, userID uuid.UUID, subject, text string, at time.Time) (uuid.UUID, error) {
	row, err := activitiesdb.New(tx).CreateActivity(ctx, activitiesdb.CreateActivityParams{
		PersonID: personID, Kind: string(KindEmail), Summary: subject, Details: text,
		OccurredAt: at, RecordedBy: uuid.NullUUID{UUID: userID, Valid: true},
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("activities: logging an email: %w", err)
	}
	return row.ID, nil
}
