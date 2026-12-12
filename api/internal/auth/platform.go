package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
)

// AccountCounts counts accounts for the admin panel (decision 0075).
type AccountCounts struct {
	Accounts, Locked, Admins, CreatedSince int64
}

// PlatformCounts counts accounts. tx must come from database.WithUser for
// a platform administrator; the database refuses anyone else (SQLSTATE
// 42501).
func PlatformCounts(ctx context.Context, tx pgx.Tx, since time.Time) (AccountCounts, error) {
	r, err := authdb.New(tx).PlatformAccountCounts(ctx, since)
	if err != nil {
		return AccountCounts{}, fmt.Errorf("auth: counting accounts: %w", err)
	}
	return AccountCounts{Accounts: r.Accounts, Locked: r.Locked, Admins: r.Admins, CreatedSince: r.CreatedSince}, nil
}

// PlatformAccount is an account as platform administrators see it. DisplayName
// and Email are personal data: never log them.
type PlatformAccount struct {
	ID          uuid.UUID
	DisplayName string
	Email       string
}

// PlatformPeople names the given accounts. tx must come from
// database.WithUser for a platform administrator.
func PlatformPeople(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]PlatformAccount, error) {
	out := make(map[uuid.UUID]PlatformAccount, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := authdb.New(tx).PlatformUserNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("auth: naming accounts: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = PlatformAccount{ID: r.ID, DisplayName: r.DisplayName, Email: r.Email}
	}
	return out, nil
}
