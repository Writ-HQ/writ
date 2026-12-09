// Package apikeys owns the workspace API keys other tools use to call the
// API (decision 0056). A key acts as the member who made it, limited to
// its workspace, its role and the operations marked x-writ-api-key in the
// contract; httpserver applies those limits on every request. Only a
// SHA-256 hash of each key's secret is kept, and the secret is never
// logged.
package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apikeys/apikeysdb"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

const (
	// Prefix starts every key, so that it can be told from a sign-in
	// token and found by secret scanners.
	Prefix = "writ_"
	// secretBytes of randomness, encoded unpadded base64url.
	secretBytes = 32
	tokenLength = len(Prefix) + 43
	// shownLength is how much of a key is kept and shown to tell keys
	// apart: the prefix and six characters.
	shownLength = len(Prefix) + 6

	// MaxLive is the most keys a tenant may have that are neither revoked
	// nor expired.
	MaxLive = 25
	// MaxNameRunes is the longest name.
	MaxNameRunes = 100
	// MaxLifetime is how far ahead a key's expiry may be.
	MaxLifetime = 2 * 365 * 24 * time.Hour
	// UsageDays is the period requests are summed over in a list.
	UsageDays = 30

	// DefaultPageSize is a page of keys when none is asked for.
	DefaultPageSize = 50
	// MaxPageSize is the largest page of keys.
	MaxPageSize = 100
)

var (
	// ErrNotFound means no such key in the tenant.
	ErrNotFound = errors.New("apikeys: not found")
	// ErrForbidden means the caller's role may not manage keys, or not
	// give a key that role.
	ErrForbidden = errors.New("apikeys: not allowed")
	// ErrTooMany means the tenant has MaxLive keys.
	ErrTooMany = errors.New("apikeys: too many live keys")
	// ErrInvalidCursor means a cursor that names no key of the tenant.
	ErrInvalidCursor = errors.New("apikeys: invalid cursor")
)

// InvalidError is a field the request got wrong.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "apikeys: " + e.Message }

// Teammate is a member as a key shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Status says whether a key works.
type Status string

// What a key's status can be.
const (
	StatusActive   Status = "active"
	StatusRevoked  Status = "revoked"
	StatusExpired  Status = "expired"
	StatusInactive Status = "inactive"
)

// Key is a key as it is listed; never with its secret.
type Key struct {
	ID         uuid.UUID
	Name       string
	Role       tenants.Role
	Prefix     string
	CreatedBy  *Teammate
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	RevokedBy  *Teammate
	// Requests in the last UsageDays days.
	Requests int64
	Status   Status
}

// Created is a key just made, with its secret, which is never shown again.
type Created struct {
	Key
	Token string
}

// New is what a key is made from.
type New struct {
	Name      string
	Role      tenants.Role
	ExpiresAt *time.Time
}

// Users finds the member a key acts as. *auth.Service implements it.
type Users interface {
	User(ctx context.Context, id uuid.UUID) (auth.User, error)
}

// DB is the application pool: plain queries to find a key before its
// tenant is known, and transactions for everything else.
type DB interface {
	apikeysdb.DBTX
	database.Beginner
}

// Service makes, lists, revokes and checks keys.
type Service struct {
	db    DB
	users Users
	now   func() time.Time
}

// NewService returns a Service.
func NewService(db DB, users Users) *Service {
	return &Service{db: db, users: users, now: time.Now}
}

// IsKey reports whether a bearer token is meant as an API key rather than
// a sign-in token, by its prefix alone.
func IsKey(token string) bool { return strings.HasPrefix(token, Prefix) }

func hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// wellFormed checks the shape of a key before the database is asked.
func wellFormed(token string) bool {
	if len(token) != tokenLength || !IsKey(token) {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(token[len(Prefix):])
	return err == nil
}

// Authenticate finds the live key a token is and the member it acts as,
// and counts the request. It returns an error wrapping
// auth.ErrInvalidToken for a token that is no live key, and
// auth.ErrAccountDisabled when the member's account is disabled. Whether
// the member is still on the team, and what the key may call, is checked
// for each request by httpserver.
func (s *Service) Authenticate(ctx context.Context, token string) (auth.User, auth.APIKey, error) {
	if !wellFormed(token) {
		return auth.User{}, auth.APIKey{}, fmt.Errorf("%w: not an API key", auth.ErrInvalidToken)
	}
	row, err := apikeysdb.New(s.db).FindAPIKey(ctx, hash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.APIKey{}, fmt.Errorf("%w: no live API key", auth.ErrInvalidToken)
	}
	if err != nil {
		return auth.User{}, auth.APIKey{}, fmt.Errorf("apikeys: finding a key: %w", err)
	}
	user, err := s.users.User(ctx, row.UserID)
	if err != nil {
		return auth.User{}, auth.APIKey{}, err
	}
	err = database.WithTenant(ctx, s.db, row.TenantID, user.ID, func(tx pgx.Tx) error {
		q := apikeysdb.New(tx)
		if err := q.TouchAPIKey(ctx, row.ApiKeyID); err != nil {
			return err
		}
		return q.CountAPIKeyUse(ctx, row.ApiKeyID)
	})
	if err != nil {
		return auth.User{}, auth.APIKey{}, fmt.Errorf("apikeys: counting a use: %w", err)
	}
	return user, auth.APIKey{ID: row.ApiKeyID, TenantID: row.TenantID, Role: row.Role}, nil
}

// Create makes a key that acts as the caller. Its role may not be above
// the caller's own.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, in New) (Created, error) {
	if !m.Role.Can(tenants.APIKeyManage) {
		return Created{}, ErrForbidden
	}
	name, err := validName(in.Name)
	if err != nil {
		return Created{}, err
	}
	switch in.Role {
	case tenants.RoleAdmin, tenants.RoleStaff, tenants.RoleVolunteer:
	default:
		return Created{}, &InvalidError{Field: "role", Required: in.Role == "", Message: "role must be admin, staff or volunteer."}
	}
	if in.Role.AtMost(m.Role) != in.Role {
		return Created{}, ErrForbidden
	}
	now := s.now()
	if in.ExpiresAt != nil && (!in.ExpiresAt.After(now) || in.ExpiresAt.After(now.Add(MaxLifetime))) {
		return Created{}, &InvalidError{Field: "expires_at", Message: "expires_at must be in the future and at most two years ahead."}
	}
	secret := make([]byte, secretBytes)
	if _, err := rand.Read(secret); err != nil {
		return Created{}, fmt.Errorf("apikeys: making a secret: %w", err)
	}
	token := Prefix + base64.RawURLEncoding.EncodeToString(secret)

	var out Created
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := apikeysdb.New(tx)
		if err := q.LockAPIKeys(ctx); err != nil {
			return err
		}
		n, err := q.CountLiveAPIKeys(ctx)
		if err != nil {
			return err
		}
		if n >= MaxLive {
			return ErrTooMany
		}
		row, err := q.CreateAPIKey(ctx, apikeysdb.CreateAPIKeyParams{
			UserID: user.ID, Name: name, Role: string(in.Role), Prefix: token[:shownLength], SecretHash: hash(token), ExpiresAt: in.ExpiresAt,
		})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "api_key.created", EntityType: "api_key", EntityID: row.ID,
			Metadata: map[string]any{"role": row.Role, "expires": row.ExpiresAt != nil},
		}); err != nil {
			return err
		}
		keys, err := s.load(ctx, tx, []apikeysdb.ApiKey{row})
		if err != nil {
			return err
		}
		out = Created{Key: keys[0], Token: token}
		return nil
	})
	if err != nil {
		return Created{}, wrap("making a key", err)
	}
	return out, nil
}

// List returns one page of the tenant's keys, newest first, and the
// cursor for the next ("" on the last).
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Key, string, error) {
	if !m.Role.Can(tenants.APIKeyManage) {
		return nil, "", ErrForbidden
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var (
		out  []Key
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := apikeysdb.New(tx)
		if after != uuid.Nil {
			ok, err := q.APIKeyExists(ctx, after)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListAPIKeys(ctx, apikeysdb.ListAPIKeysParams{After: after, PageSize: int32(limit) + 1}) //nolint:gosec // at most MaxPageSize+1
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out, err = s.load(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing keys", err)
	}
	return out, next, nil
}

// Revoke stops a key working, for good. Revoking a key already revoked
// changes nothing.
func (s *Service) Revoke(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if !m.Role.Can(tenants.APIKeyManage) {
		return ErrForbidden
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := apikeysdb.New(tx)
		n, err := q.RevokeAPIKey(ctx, apikeysdb.RevokeAPIKeyParams{ID: id, RevokedBy: uuid.NullUUID{UUID: user.ID, Valid: true}})
		if err != nil {
			return err
		}
		if n == 0 {
			ok, err := q.APIKeyExists(ctx, id)
			if err != nil {
				return err
			}
			if !ok {
				return ErrNotFound
			}
			return nil
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "api_key.revoked", EntityType: "api_key", EntityID: id,
		})
	})
	if err != nil {
		return wrap("revoking a key", err)
	}
	return nil
}

// load fills in who made and revoked each key, its use and its status.
func (s *Service) load(ctx context.Context, tx pgx.Tx, rows []apikeysdb.ApiKey) ([]Key, error) {
	var ids, users []uuid.UUID
	for _, r := range rows {
		ids = append(ids, r.ID)
		users = append(users, r.UserID)
		if r.RevokedBy.Valid {
			users = append(users, r.RevokedBy.UUID)
		}
	}
	now := s.now()
	since := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day()-(UsageDays-1), 0, 0, 0, 0, time.UTC)
	uses, err := apikeysdb.New(tx).RequestsSince(ctx, apikeysdb.RequestsSinceParams{Ids: ids, Since: since})
	if err != nil {
		return nil, err
	}
	requests := make(map[uuid.UUID]int64, len(uses))
	for _, u := range uses {
		requests[u.ApiKeyID] = u.Requests
	}
	people, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	active, err := tenants.ActiveRoles(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	mate := func(id uuid.UUID) *Teammate {
		p, ok := people[id]
		if !ok {
			return nil
		}
		return &Teammate{ID: id, DisplayName: p.DisplayName}
	}
	out := make([]Key, len(rows))
	for i, r := range rows {
		k := Key{
			ID: r.ID, Name: r.Name, Role: tenants.Role(r.Role), Prefix: r.Prefix, CreatedBy: mate(r.UserID), CreatedAt: r.CreatedAt,
			ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt, RevokedAt: r.RevokedAt, Requests: requests[r.ID], Status: StatusActive,
		}
		if r.RevokedBy.Valid {
			k.RevokedBy = mate(r.RevokedBy.UUID)
		}
		_, makerActive := active[r.UserID]
		switch {
		case r.RevokedAt != nil:
			k.Status = StatusRevoked
		case r.ExpiresAt != nil && !r.ExpiresAt.After(now):
			k.Status = StatusExpired
		case !makerActive:
			k.Status = StatusInactive
		}
		out[i] = k
	}
	return out, nil
}

func validName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", &InvalidError{Field: "name", Required: true, Message: "name is required."}
	}
	if utf8.RuneCountInString(s) > MaxNameRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", &InvalidError{Field: "name", Message: fmt.Sprintf("name must be one line of at most %d characters.", MaxNameRunes)}
	}
	return s, nil
}

func encodeCursor(id uuid.UUID) string { return base64.RawURLEncoding.EncodeToString(id[:]) }

func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}

func wrap(doing string, err error) error {
	var inv *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrTooMany) || errors.Is(err, ErrInvalidCursor) || errors.As(err, &inv) {
		return err
	}
	return fmt.Errorf("apikeys: %s: %w", doing, err)
}
