package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
)

// Errors from closing an account (decision 0078).
var (
	// ErrAccountClosed means the account was already closed.
	ErrAccountClosed = errors.New("auth: the account is closed")
	// ErrAdminAccount means the account is a platform administrator's,
	// which is not closed until the rights are taken away.
	ErrAdminAccount = errors.New("auth: the account is a platform administrator's")
	// ErrOnAWorkspace means the account is still on a workspace.
	ErrOnAWorkspace = errors.New("auth: the account is still on a workspace")
)

// AccountStatus is whether an account can sign in, is locked, or is
// closed.
type AccountStatus string

// The statuses, as the API names them.
const (
	AccountActive AccountStatus = "active"
	AccountLocked AccountStatus = "locked"
	AccountClosed AccountStatus = "closed"
)

// AdminAccount is an account as the admin panel shows it. DisplayName and
// Email are personal data: never log them. Subject, the account's id at
// the identity provider, is only set by PlatformAccountByID, for closing
// it, and is never shown.
type AdminAccount struct {
	ID            uuid.UUID
	DisplayName   string
	Email         string
	Locale        string
	PlatformAdmin bool
	LockedAt      *time.Time
	ClosedAt      *time.Time
	CreatedAt     time.Time
	// Workspaces counts the live workspaces it is an active member of; 0
	// from PlatformAccountByID, which lists them instead.
	Workspaces int64
	Subject    string
}

// Status says whether the account can sign in, is locked or is closed.
func (a AdminAccount) Status() AccountStatus {
	switch {
	case a.ClosedAt != nil:
		return AccountClosed
	case a.LockedAt != nil:
		return AccountLocked
	default:
		return AccountActive
	}
}

// AccountFilter narrows PlatformAccounts. Nil fields do not filter.
type AccountFilter struct {
	Query       *string
	Status      *AccountStatus
	Admin       *bool
	NoWorkspace *bool
	After       uuid.UUID
	Limit       int
}

func when(set bool, t time.Time) *time.Time {
	if !set {
		return nil
	}
	return &t
}

// PlatformAccounts lists accounts, newest first. tx must come from
// database.WithUser for a platform administrator; the database refuses
// anyone else (SQLSTATE 42501).
func PlatformAccounts(ctx context.Context, tx pgx.Tx, f AccountFilter) ([]AdminAccount, error) {
	p := authdb.PlatformAccountsParams{Query: f.Query, RowLimit: int32(f.Limit)} //nolint:gosec // the handler caps the limit
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	if f.Admin != nil {
		p.Admin = pgtype.Bool{Bool: *f.Admin, Valid: true}
	}
	if f.NoWorkspace != nil {
		p.NoWorkspace = pgtype.Bool{Bool: *f.NoWorkspace, Valid: true}
	}
	if f.After != uuid.Nil {
		p.After = uuid.NullUUID{UUID: f.After, Valid: true}
	}
	rows, err := authdb.New(tx).PlatformAccounts(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("auth: listing accounts: %w", err)
	}
	out := make([]AdminAccount, len(rows))
	for i, r := range rows {
		out[i] = AdminAccount{
			ID: r.ID, DisplayName: r.DisplayName, Email: r.Email, Locale: r.Locale, PlatformAdmin: r.PlatformAdmin,
			LockedAt: when(r.HasDisabled, r.DisabledAt), ClosedAt: when(r.HasClosed, r.ClosedAt),
			CreatedAt: r.CreatedAt, Workspaces: r.Workspaces,
		}
	}
	return out, nil
}

// PlatformAccountByID reads one account, with its subject
// (ErrNoSuchAccount if there is none). tx as for PlatformAccounts.
func PlatformAccountByID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AdminAccount, error) {
	r, err := authdb.New(tx).PlatformAccount(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return AdminAccount{}, ErrNoSuchAccount
	case err != nil:
		return AdminAccount{}, fmt.Errorf("auth: reading an account: %w", err)
	}
	return AdminAccount{
		ID: r.ID, DisplayName: r.DisplayName, Email: r.Email, Locale: r.Locale, PlatformAdmin: r.PlatformAdmin,
		LockedAt: when(r.HasDisabled, r.DisabledAt), ClosedAt: when(r.HasClosed, r.ClosedAt),
		CreatedAt: r.CreatedAt, Subject: r.ExternalAuthID,
	}, nil
}

// AccountEvent is one of an account's security events. Details never hold
// a secret: a method's name, or who locked the account and why.
type AccountEvent struct {
	ID        uuid.UUID
	Type      string
	Details   map[string]any
	CreatedAt time.Time
}

// PlatformAccountEvents returns the account's latest security events,
// newest first, at most limit. tx as for PlatformAccounts.
func PlatformAccountEvents(ctx context.Context, tx pgx.Tx, id uuid.UUID, limit int) ([]AccountEvent, error) {
	rows, err := authdb.New(tx).PlatformAccountEvents(ctx, authdb.PlatformAccountEventsParams{
		UserID: id, RowLimit: int32(limit), //nolint:gosec // callers pass small constants
	})
	if err != nil {
		return nil, fmt.Errorf("auth: reading an account's events: %w", err)
	}
	out := make([]AccountEvent, len(rows))
	for i, r := range rows {
		details := map[string]any{}
		if len(r.Metadata) > 0 {
			if err := json.Unmarshal(r.Metadata, &details); err != nil {
				return nil, fmt.Errorf("auth: reading an account's events: %w", err)
			}
		}
		out[i] = AccountEvent{ID: r.ID, Type: r.EventType, Details: details, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// TermsAccepted is one version of the terms an account agreed to.
type TermsAccepted struct {
	Version    string
	AcceptedAt time.Time
}

// PlatformAccountTerms lists the terms the account agreed to, oldest
// first. tx as for PlatformAccounts.
func PlatformAccountTerms(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]TermsAccepted, error) {
	rows, err := authdb.New(tx).PlatformAccountTerms(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("auth: reading an account's terms: %w", err)
	}
	out := make([]TermsAccepted, len(rows))
	for i, r := range rows {
		out[i] = TermsAccepted{Version: r.Version, AcceptedAt: r.AcceptedAt}
	}
	return out, nil
}

// SetLockedByID locks or unlocks the account and says whether anything
// changed (ErrNoSuchAccount, ErrOwnAccount). A closed account is left as
// it is. The users trigger records the security event, with the caller and
// reason, at most MaxReasonRunes. tx as for PlatformAccounts.
func SetLockedByID(ctx context.Context, tx pgx.Tx, id uuid.UUID, locked bool, reason string) (bool, error) {
	r, err := authdb.New(tx).SetAccountLocked(ctx, authdb.SetAccountLockedParams{UserID: id, Locked: locked, Reason: reason})
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "WRT01":
		return false, ErrOwnAccount
	case err != nil:
		return false, err
	case !r.Found:
		return false, ErrNoSuchAccount
	}
	return r.Changed, nil
}

// CloseByID closes the account in Writ once it is on no workspace: it is
// locked, its name, address and picture are removed and account.closed is
// recorded (ErrNoSuchAccount, ErrAccountClosed, ErrAdminAccount,
// ErrOnAWorkspace, ErrOwnAccount). tx as for PlatformAccounts.
func CloseByID(ctx context.Context, tx pgx.Tx, id uuid.UUID, reason string) error {
	result, err := authdb.New(tx).CloseAccount(ctx, authdb.CloseAccountParams{UserID: id, Reason: reason})
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "WRT01":
		return ErrOwnAccount
	case err != nil:
		return err
	}
	switch result {
	case "closed":
		return nil
	case "not_found":
		return ErrNoSuchAccount
	case "already_closed":
		return ErrAccountClosed
	case "platform_admin":
		return ErrAdminAccount
	case "on_a_workspace":
		return ErrOnAWorkspace
	default:
		return fmt.Errorf("auth: closing an account: unexpected %q", result)
	}
}
