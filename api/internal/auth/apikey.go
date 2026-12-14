package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// APIKey is the workspace API key a request was made with (decision 0056).
// The request's User is the member who made the key; the key limits it to
// one tenant, a role and some operations.
type APIKey struct {
	ID       uuid.UUID
	TenantID uuid.UUID
	// Role is the most the key may do, a tenants.Role ("admin", "staff"
	// or "volunteer"); a string, because tenants depends on auth.
	Role string
}

type apiKeyKey struct{}

// ContextWithAPIKey returns ctx carrying the request's API key.
func ContextWithAPIKey(ctx context.Context, k APIKey) context.Context {
	return context.WithValue(ctx, apiKeyKey{}, k)
}

// APIKeyFromContext returns the API key the request was made with. ok is
// false for a request made with a sign-in, or none.
func APIKeyFromContext(ctx context.Context) (k APIKey, ok bool) {
	k, ok = ctx.Value(apiKeyKey{}).(APIKey)
	return k, ok
}

// User returns an existing user by id, for a request that names them
// some other way than with a token, such as an API key. It returns
// ErrAccountDisabled for a disabled account and ErrInvalidToken for one
// that does not exist. Nothing is provisioned or synced.
func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error) {
	var row authdb.User
	err := database.WithUser(ctx, s.db, id, func(tx pgx.Tx) error {
		var err error
		row, err = authdb.New(tx).GetUser(ctx, id)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return User{}, fmt.Errorf("%w: the user is gone", ErrInvalidToken)
	case err != nil:
		return User{}, fmt.Errorf("auth: reading user: %w", err)
	case row.DisabledAt != nil:
		return User{}, ErrAccountDisabled
	}
	return User{ID: row.ID, Email: row.Email, DisplayName: row.DisplayName, Locale: row.Locale, PlatformAdmin: row.PlatformAdmin, Subject: row.ExternalAuthID, Avatar: row.Avatar, TourSeenAt: row.TourSeenAt}, nil
}
