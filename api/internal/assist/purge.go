package assist

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
)

// PurgeSuggestionsOf deletes for good the suggestions about people being
// erased or purged, and the Ask Writ conversations that used their
// records. Only the purge tool calls it, inside
// database.WithPurge.
func PurgeSuggestionsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := assistdb.New(tx)
	asked, err := q.PurgeAskConversationsOf(ctx, personIDs)
	if err != nil {
		return 0, err
	}
	suggested, err := q.PurgeSuggestionsOf(ctx, personIDs)
	return asked + suggested, err
}

// IntakeKept is how long intake proposals are kept, decided or not: as
// long as an email no one files (cases.UnfiledEmailKept), since they hold
// what it said and may name someone who is not a person in Writ.
const IntakeKept = 30 * 24 * time.Hour

// PurgeOldSuggestions deletes for good the suggestions older than
// SuggestionsKept, and intake proposals older than IntakeKept, decided or
// not, and Ask Writ conversations older than AskKept. Only the purge tool calls it.
func PurgeOldSuggestions(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	q := assistdb.New(tx)
	intake, err := q.PurgeAssistantBefore(ctx, assistdb.PurgeAssistantBeforeParams{Assistant: string(Intake), Before: now.Add(-IntakeKept).UTC()})
	if err != nil {
		return 0, err
	}
	asked, err := q.PurgeAskConversationsBefore(ctx, now.Add(-AskKept).UTC())
	if err != nil {
		return 0, err
	}
	rest, err := q.PurgeSuggestionsBefore(ctx, now.Add(-SuggestionsKept).UTC())
	return intake + asked + rest, err
}

// PurgeUsage deletes the daily token counts older than UsageKept. They
// hold numbers only, so this is housekeeping, not erasure.
func PurgeUsage(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return assistdb.New(tx).PurgeUsageBefore(ctx, now.Add(-UsageKept).UTC())
}
