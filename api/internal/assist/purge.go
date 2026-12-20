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

// PurgeOldSuggestions deletes for good the suggestions older than
// SuggestionsKept, decided or not. Only the purge tool calls it.
func PurgeOldSuggestions(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return assistdb.New(tx).PurgeSuggestionsBefore(ctx, now.Add(-SuggestionsKept).UTC())
}

// PurgeUsage deletes the daily token counts older than UsageKept. They
// hold numbers only, so this is housekeeping, not erasure.
func PurgeUsage(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return assistdb.New(tx).PurgeUsageBefore(ctx, now.Add(-UsageKept).UTC())
}
