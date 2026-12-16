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

// PasswordResets keeps Writ's side of a password reset (decision 0069,
// phase 3): whose it is, and that it happened. The identity provider
// keeps the password.
type PasswordResets struct{ db database.Beginner }

// NewPasswordResets returns a PasswordResets. db is the application pool.
func NewPasswordResets(db database.Beginner) *PasswordResets { return &PasswordResets{db: db} }

const eventPasswordReset = "password.reset"

// AsUser runs fn in a transaction as the user for a subject of the
// identity provider, making the user if they never reached the API, as
// their first request would. email is the address the provider has
// verified, stored as a profile sync would store it. It must never be
// called with a subject the provider did not just vouch for. A user
// whose account is disabled is ErrAccountDisabled.
func (p *PasswordResets) AsUser(ctx context.Context, subject, email, locale string, fn func(tx pgx.Tx, userID uuid.UUID) error) error {
	address := emailFromClaim(email)
	if address == nil {
		return fmt.Errorf("auth: the identity provider's address for the user is not usable")
	}
	row, err := provisionSubject(ctx, p.db, subject, address, locale)
	if err != nil {
		return err
	}
	return database.WithUser(ctx, p.db, row.ID, func(tx pgx.Tx) error {
		if row.Email == nil || *row.Email != *address {
			q := authdb.New(tx)
			if err := q.SetCurrentUserEmail(ctx, address); err != nil {
				return fmt.Errorf("auth: storing the address: %w", err)
			}
			if row.Email != nil {
				if _, err := q.InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{EventType: eventEmailChanged, Metadata: json.RawMessage(`{}`)}); err != nil {
					return fmt.Errorf("auth: recording the address change: %w", err)
				}
			}
		}
		return fn(tx, row.ID)
	})
}

// Reset sets a subject's new password at the identity provider and
// records it, as SignInMethods.Change does: the event is written first
// and committed only once change succeeds. It also ends every login of
// the user's that started before it.
func (p *PasswordResets) Reset(ctx context.Context, subject string, change func(tx pgx.Tx, userID uuid.UUID) error) error {
	row, err := provisionSubject(ctx, p.db, subject, nil, "en")
	if err != nil {
		return err
	}
	return database.WithUser(ctx, p.db, row.ID, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		if _, err := q.LockCurrentUser(ctx); err != nil {
			return fmt.Errorf("auth: locking the user: %w", err)
		}
		if _, err := q.InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{EventType: eventPasswordReset, Metadata: json.RawMessage(`{}`)}); err != nil {
			return fmt.Errorf("auth: recording the password reset: %w", err)
		}
		// Every login that started before now is refused (decision 0069):
		// whoever knew the old password is signed out everywhere.
		if err := q.EndCurrentUserSessions(ctx); err != nil {
			return fmt.Errorf("auth: ending the user's logins: %w", err)
		}
		return change(tx, row.ID)
	})
}

// Address is the user's verified address, or "" when there is none or
// the account is disabled.
func (p *PasswordResets) Address(ctx context.Context, userID uuid.UUID) (string, error) {
	address, _, err := p.Contact(ctx, userID)
	return address, err
}

// Contact is the user's verified address, or "" as Address says, and
// their locale.
func (p *PasswordResets) Contact(ctx context.Context, userID uuid.UUID) (address, locale string, err error) {
	err = database.WithUser(ctx, p.db, userID, func(tx pgx.Tx) error {
		row, err := authdb.New(tx).GetUser(ctx, userID)
		if err == nil && row.Email != nil && row.DisabledAt == nil {
			address, locale = *row.Email, row.Locale
		}
		return err
	})
	if err != nil {
		return "", "", fmt.Errorf("auth: reading the user's address: %w", err)
	}
	return address, locale, nil
}

// provisionSubject finds or makes the user; a new one gets the address.
func provisionSubject(ctx context.Context, db database.Beginner, subject string, email *string, locale string) (authdb.User, error) {
	var row authdb.User
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		row, err = authdb.New(tx).ProvisionUser(ctx, authdb.ProvisionUserParams{ExternalAuthID: subject, Email: email, Locale: locale})
		return err
	})
	if err != nil {
		return authdb.User{}, fmt.Errorf("auth: provisioning the user: %w", err)
	}
	if row.DisabledAt != nil {
		return authdb.User{}, ErrAccountDisabled
	}
	return row, nil
}
