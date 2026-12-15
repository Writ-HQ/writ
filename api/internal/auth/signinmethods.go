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
type SignInMethods struct {
	db     database.Beginner
	notify Notify
}

// Notify queues what a change tells its person, in the change's
// transaction (decision 0069: an email, so they notice one they did not
// make).
type Notify func(ctx context.Context, tx pgx.Tx, userID uuid.UUID, added bool, method string) error

// NewSignInMethods returns a SignInMethods. db is the application pool.
func NewSignInMethods(db database.Beginner) *SignInMethods { return &SignInMethods{db: db} }

// WithNotify tells people of every change through n; nil tells nobody.
func (m *SignInMethods) WithNotify(n Notify) *SignInMethods {
	m.notify = n
	return m
}

// ChangeAs is Change for a subject of the identity provider, while they
// sign in: the user is made if they never reached the API, as their
// first request would. It must never be called with a subject the
// provider did not just vouch for. A disabled account is
// ErrAccountDisabled, and nothing changes.
func (m *SignInMethods) ChangeAs(ctx context.Context, subject string, added bool, method string, change func() error) error {
	row, err := provisionSubject(ctx, m.db, subject, nil, "en")
	if err != nil {
		return err
	}
	return m.Change(ctx, row.ID, added, method, change)
}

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
		if m.notify != nil {
			if err := m.notify(ctx, tx, userID, added, method); err != nil {
				return err
			}
		}
		return change()
	})
}
