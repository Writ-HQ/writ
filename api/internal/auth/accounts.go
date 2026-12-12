package auth

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// Errors from Accounts.
var (
	// ErrNotPlatformAdmin means the caller is not a platform administrator.
	ErrNotPlatformAdmin = errors.New("auth: only a platform administrator may do this")
	// ErrNoSuchAccount means no account has the email address.
	ErrNoSuchAccount = errors.New("auth: no account has that address")
	// ErrAmbiguousAccount means more than one account has the address.
	ErrAmbiguousAccount = errors.New("auth: more than one account has that address")
	// ErrOwnAccount means an administrator tried to lock or unlock
	// themselves.
	ErrOwnAccount = errors.New("auth: an administrator cannot lock or unlock their own account")
)

// InvalidError reports input that failed validation. It never repeats the
// value.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "auth: " + e.Message }

// MaxReasonRunes is the longest reason for locking or unlocking an
// account.
const MaxReasonRunes = 200

// Accounts lets platform administrators lock and unlock accounts, so
// that shutting someone out needs no database access (decision 0021).
// Locking sets the kill switch the API checks on every request.
type Accounts struct {
	db database.Beginner
}

// NewAccounts returns an Accounts. db is the application pool.
func NewAccounts(db database.Beginner) *Accounts {
	return &Accounts{db: db}
}

// SetLocked locks or unlocks the account with the email address and says
// which account it was and whether it is now locked. reason is why, for
// the account's security events: a ticket number, never personal data.
// The database checks the caller again.
func (a *Accounts) SetLocked(ctx context.Context, caller User, email string, locked bool, reason string) (uuid.UUID, bool, error) {
	if !caller.PlatformAdmin {
		return uuid.Nil, false, ErrNotPlatformAdmin
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(email) > 254 || !strings.Contains(email, "@") {
		return uuid.Nil, false, &InvalidError{Field: "email", Message: "email must be an email address."}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > MaxReasonRunes {
		return uuid.Nil, false, &InvalidError{Field: "reason", Message: "reason must be 1 to 200 characters."}
	}
	var row authdb.SetAccountDisabledRow
	err := database.WithUser(ctx, a.db, caller.ID, func(tx pgx.Tx) error {
		var err error
		row, err = authdb.New(tx).SetAccountDisabled(ctx, authdb.SetAccountDisabledParams{
			Email: email, Disabled: locked, Reason: reason,
		})
		if err != nil {
			return err
		}
		action := adminlog.AccountUnlocked
		if locked {
			action = adminlog.AccountLocked
		}
		return adminlog.Record(ctx, tx, adminlog.Event{Action: action, Target: adminlog.TargetUser, TargetID: row.UserID, Reason: reason})
	})
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return row.UserID, row.Locked, nil
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, false, ErrNoSuchAccount
	case errors.As(err, &pgErr) && pgErr.Code == "42501":
		return uuid.Nil, false, ErrNotPlatformAdmin
	case errors.As(err, &pgErr) && pgErr.Code == "21000":
		return uuid.Nil, false, ErrAmbiguousAccount
	case errors.As(err, &pgErr) && pgErr.Code == "WRT01":
		return uuid.Nil, false, ErrOwnAccount
	default:
		return uuid.Nil, false, err
	}
}
