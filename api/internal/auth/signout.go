package auth

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

const eventSessionsEnded = "sessions.ended"

// EndSessions ends every login of the user's that started before now,
// the caller's own included, as a password reset does (decision 0069),
// and records it as a security event. It ends nothing on a server that
// does not ask the identity provider about tokens: the handler refuses
// there.
func (a *Accounts) EndSessions(ctx context.Context, userID uuid.UUID) error {
	return database.WithUser(ctx, a.db, userID, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		if _, err := q.LockCurrentUser(ctx); err != nil {
			return fmt.Errorf("auth: locking the user: %w", err)
		}
		if _, err := q.InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{EventType: eventSessionsEnded, Metadata: json.RawMessage(`{}`)}); err != nil {
			return fmt.Errorf("auth: recording the sign-out: %w", err)
		}
		if err := q.EndCurrentUserSessions(ctx); err != nil {
			return fmt.Errorf("auth: ending the user's logins: %w", err)
		}
		return nil
	})
}
