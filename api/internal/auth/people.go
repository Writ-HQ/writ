package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
)

// Person is a user as the other members of a tenant see them: who they
// are, not what they may do. Email and DisplayName are personal data:
// never log them.
type Person struct {
	ID uuid.UUID
	// Email is nil until the identity provider has supplied a verified
	// address.
	Email       *string
	DisplayName string
}

// People returns who the given users are, read inside tx. It is how other
// modules show users without querying the users table, which this module
// owns.
//
// tx must come from database.WithTenant: row-level security then shows
// the caller and the members of that tenant, and anyone else is left out
// of the result.
func People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Person, error) {
	out := make(map[uuid.UUID]Person, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := authdb.New(tx).ListPeopleByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("auth: looking up people: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = Person{ID: row.ID, Email: row.Email, DisplayName: row.DisplayName}
	}
	return out, nil
}

// UsersWithEmail returns the ids of the users tx may see whose verified
// address is email, whatever its case. Inside database.WithTenant those
// are the caller and the members of that tenant, so it can say whether an
// address belongs to someone on the team, never whether it is anywhere
// else in Writ.
func UsersWithEmail(ctx context.Context, tx pgx.Tx, email string) ([]uuid.UUID, error) {
	ids, err := authdb.New(tx).ListUserIDsByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("auth: looking up an address: %w", err)
	}
	return ids, nil
}

// ActiveUsersWithEmail is UsersWithEmail without the accounts that are
// locked: for deciding whether mail from an address is from someone on
// the team who may still act.
func ActiveUsersWithEmail(ctx context.Context, tx pgx.Tx, email string) ([]uuid.UUID, error) {
	ids, err := authdb.New(tx).ListActiveUserIDsByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("auth: looking up an address: %w", err)
	}
	return ids, nil
}
