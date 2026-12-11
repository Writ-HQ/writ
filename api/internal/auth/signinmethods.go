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

// SignInMethods records changes to how people sign in, which the identity
// provider keeps, as security events.
type SignInMethods struct{ db database.Beginner }

// NewSignInMethods returns a SignInMethods. db is the application pool.
func NewSignInMethods(db database.Beginner) *SignInMethods { return &SignInMethods{db: db} }

// Change makes a change at the identity provider and records it. The
// event is written first and committed only once change succeeds, so that
// none happens without its event (short of the commit itself failing).
// One user's changes run one at a time. change's error is returned as it
// is.
func (m *SignInMethods) Change(ctx context.Context, userID uuid.UUID, added bool, method string, change func() error) error {
	event := "sign_in_method.removed"
	if added {
		event = "sign_in_method.added"
	}
	metadata, err := json.Marshal(map[string]string{"method": method})
	if err != nil {
		return err
	}
	return database.WithUser(ctx, m.db, userID, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		if _, err := q.LockCurrentUser(ctx); err != nil {
			return fmt.Errorf("auth: locking the user: %w", err)
		}
		if _, err := q.InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{EventType: event, Metadata: metadata}); err != nil {
			return fmt.Errorf("auth: recording the sign-in method change: %w", err)
		}
		return change()
	})
}
