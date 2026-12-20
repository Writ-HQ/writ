package assist

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
)

// PurgeSuggestionsOf deletes for good the suggestions about people being
// erased or purged. Only the purge tool calls it, inside
// database.WithPurge.
func PurgeSuggestionsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return assistdb.New(tx).PurgeSuggestionsOf(ctx, personIDs)
}

// IntakeKept is how long intake proposals are kept, decided or not: as
// long as an email no one files (cases.UnfiledEmailKept), since they hold
// what it said and may name someone who is not a person in Writ.
const IntakeKept = 30 * 24 * time.Hour

// PurgeOldSuggestions deletes for good the suggestions older than
// SuggestionsKept, and intake proposals older than IntakeKept, decided or
// not. Only the purge tool calls it.
func PurgeOldSuggestions(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	q := assistdb.New(tx)
	intake, err := q.PurgeAssistantBefore(ctx, assistdb.PurgeAssistantBeforeParams{Assistant: string(Intake), Before: now.Add(-IntakeKept).UTC()})
	if err != nil {
		return 0, err
	}
	rest, err := q.PurgeSuggestionsBefore(ctx, now.Add(-SuggestionsKept).UTC())
	return intake + rest, err
}

// PurgeUsage deletes the daily token counts older than UsageKept. They
// hold numbers only, so this is housekeeping, not erasure.
func PurgeUsage(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return assistdb.New(tx).PurgeUsageBefore(ctx, now.Add(-UsageKept).UTC())
}
