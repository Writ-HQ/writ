package social

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// TimelineThread is a conversation linked to a person, as their timeline
// shows it (decision 0054): with which account, and when the latest
// message was. The messages stay in the inbox.
type TimelineThread struct {
	ID          uuid.UUID
	Platform    string
	AccountName string
	Status      string
	At          time.Time
}

// Timeline returns up to limit of the conversations linked to a person,
// by their latest message, newest first, before (beforeAt, beforeID) when
// beforeAt is not nil, read inside tx (from database.WithTenant). The
// caller checks that the role may read the inbox.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]TimelineThread, error) {
	rows, err := socialdb.New(tx).ListTimelineThreads(ctx, socialdb.ListTimelineThreadsParams{
		PersonID: uuid.NullUUID{UUID: personID, Valid: true}, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	out := make([]TimelineThread, len(rows))
	for i, r := range rows {
		out[i] = TimelineThread{ID: r.ID, Platform: r.Platform, AccountName: r.AccountName, Status: r.Status, At: r.LastMessageAt}
	}
	return out, nil
}

// TimelineAt returns when the latest message of one of the person's
// conversations was; ok is false when there is no such conversation.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = socialdb.New(tx).TimelineThreadAt(ctx, socialdb.TimelineThreadAtParams{ID: id, PersonID: uuid.NullUUID{UUID: personID, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}
