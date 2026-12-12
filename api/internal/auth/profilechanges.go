package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// ProfileChanges keeps Writ's copy of a name or an address that the
// person just changed at the identity provider from their profile page
// (decision 0071), so that it shows at once rather than at the next
// profile sync.
type ProfileChanges struct {
	db  database.Beginner
	now func() time.Time
}

// NewProfileChanges returns a ProfileChanges. db is the application pool.
func NewProfileChanges(db database.Beginner) *ProfileChanges {
	return &ProfileChanges{db: db, now: time.Now}
}

// Rename stores the user's new name, as a profile sync would.
func (p *ProfileChanges) Rename(ctx context.Context, userID uuid.UUID, name string) error {
	err := database.WithUser(ctx, p.db, userID, func(tx pgx.Tx) error {
		_, err := authdb.New(tx).SyncCurrentUserProfile(ctx, authdb.SyncCurrentUserProfileParams{
			DisplayName: new(displayNameFromClaim(name)), SyncedAt: p.now(),
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("auth: storing the name: %w", err)
	}
	return nil
}

// ChangeEmail stores the user's new address and records the change as a
// security event (no addresses in it). change runs last, in the same
// transaction, with the old address ("" when there was none): it is where
// the identity provider gets the new one, so that the event and the copy
// are committed only if it succeeds. One user's changes run one at a time.
func (p *ProfileChanges) ChangeEmail(ctx context.Context, userID uuid.UUID, email string, change func(tx pgx.Tx, old string) error) error {
	address := emailFromClaim(email)
	if address == nil {
		return errors.New("auth: the new address is not usable")
	}
	return database.WithUser(ctx, p.db, userID, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		if _, err := q.LockCurrentUser(ctx); err != nil {
			return fmt.Errorf("auth: locking the user: %w", err)
		}
		row, err := q.GetUser(ctx, userID)
		if err != nil {
			return fmt.Errorf("auth: reading the user: %w", err)
		}
		if _, err := q.InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{EventType: eventEmailChanged, Metadata: json.RawMessage(`{}`)}); err != nil {
			return fmt.Errorf("auth: recording the address change: %w", err)
		}
		if err := q.SetCurrentUserEmail(ctx, address); err != nil {
			return fmt.Errorf("auth: storing the address: %w", err)
		}
		old := ""
		if row.Email != nil {
			old = *row.Email
		}
		return change(tx, old)
	})
}
