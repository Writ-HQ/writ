package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// MarkTourSeen records that the user finished or skipped the web app's
// welcome tour, keeping the first time.
func (a *Accounts) MarkTourSeen(ctx context.Context, userID uuid.UUID) error {
	return database.WithUser(ctx, a.db, userID, func(tx pgx.Tx) error {
		n, err := authdb.New(tx).SetCurrentUserTourSeen(ctx)
		if err != nil {
			return fmt.Errorf("auth: recording the tour: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("auth: recording the tour changed %d rows", n)
		}
		return nil
	})
}
