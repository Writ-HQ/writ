package social

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// connectTimeout bounds the call to Meta while someone waits.
const connectTimeout = 20 * time.Second

// ListAccounts returns one page of the tenant's accounts, oldest first.
func (s *Service) ListAccounts(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Account, string, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	limit = pageSize(limit)
	var rows []socialdb.SocialAccount
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = socialdb.New(tx).ListAccounts(ctx, socialdb.ListAccountsParams{
			After: after.UUID, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		return err
	})
	if err != nil {
		return nil, "", wrap("listing accounts", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1].ID)
	}
	out := make([]Account, len(rows))
	for i, r := range rows {
		out[i] = toAccount(r)
	}
	return out, next, nil
}

// Connect finishes signing in with Meta and connects every Page and
// Instagram account the person allowed. One connected to another tenant
// is left out and listed as taken: an account's messages go to one tenant.
func (s *Service) Connect(ctx context.Context, user auth.User, m tenants.Membership, code, redirectURI string, facebookOnly bool) (Connection, error) {
	if err := allowed(m, tenants.SocialManage); err != nil {
		return Connection{}, err
	}
	if !s.metaOn() {
		return Connection{}, ErrOff
	}
	if err := checkConnect(code, redirectURI); err != nil {
		return Connection{}, err
	}
	// Meta is called before the transaction, so that no lock is held while
	// waiting for it.
	callCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	grants, err := s.opts.Meta.Connect(callCtx, code, redirectURI, facebookOnly)
	cancel()
	if errors.Is(err, ErrRejected) {
		return Connection{}, invalid("code", "Meta did not accept the code: sign in with Meta again.")
	}
	if err != nil {
		return Connection{}, fmt.Errorf("%w: %w", ErrMetaUnavailable, err)
	}
	grants = usableGrants(grants)
	out := Connection{Connected: []Account{}, Taken: []Taken{}}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		out = Connection{Connected: []Account{}, Taken: []Taken{}}
		for _, g := range grants {
			sealed, err := s.opts.Sealer.Seal(g.Token, m.Tenant.ID, g.Platform, g.ExternalID)
			if err != nil {
				return err
			}
			row, err := connectOne(ctx, tx, user.ID, g, sealed)
			if errors.Is(err, errTaken) {
				out.Taken = append(out.Taken, Taken{Platform: g.Platform, ExternalID: g.ExternalID, Name: g.Name})
				continue
			}
			if err != nil {
				return err
			}
			if row, err = s.queueHistory(ctx, tx, m.Tenant.ID, row); err != nil {
				return err
			}
			out.Connected = append(out.Connected, toAccount(row))
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_account.connected",
				EntityType: "social_account", EntityID: row.ID, Metadata: map[string]any{"platform": row.Platform},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, wrap("connecting accounts", err)
}

func checkConnect(code, redirectURI string) error {
	switch {
	case strings.TrimSpace(code) == "":
		return &InvalidError{Field: "code", Required: true, Message: "code is required."}
	case len(code) > 2000:
		return invalid("code", "code must be at most 2000 characters.")
	case redirectURI == "":
		return &InvalidError{Field: "redirect_uri", Required: true, Message: "redirect_uri is required."}
	case len(redirectURI) > 2000:
		return invalid("redirect_uri", "redirect_uri must be at most 2000 characters.")
	}
	u, err := url.Parse(redirectURI)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return invalid("redirect_uri", "redirect_uri must be an http or https address.")
	}
	return nil
}

// usableGrants drops grants Writ cannot store, and repeats.
func usableGrants(grants []Grant) []Grant {
	seen := make(map[string]bool, len(grants))
	out := make([]Grant, 0, len(grants))
	for _, g := range grants {
		key := string(g.Platform) + "/" + g.ExternalID
		if (g.Platform != Facebook && g.Platform != Instagram) || !validMetaID(g.ExternalID) || g.Token == "" || seen[key] {
			continue
		}
		seen[key] = true
		if g.Name = cleanName(g.Name); g.Name == "" {
			g.Name = g.ExternalID
		}
		if g.Platform != Instagram || !validMetaID(g.PageID) {
			g.PageID = ""
		}
		out = append(out, g)
	}
	return out
}

var errTaken = errors.New("social: the account is connected to another tenant")

// connectOne connects one account, in a savepoint, so that one taken by
// another tenant leaves the others to go ahead.
func connectOne(ctx context.Context, tx pgx.Tx, userID uuid.UUID, g Grant, sealed []byte) (socialdb.SocialAccount, error) {
	var row socialdb.SocialAccount
	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		q := socialdb.New(sp)
		existing, err := q.GetAccountByExternalID(ctx, socialdb.GetAccountByExternalIDParams{
			Platform: string(g.Platform), ExternalID: g.ExternalID,
		})
		var linkedPage *string
		if g.Platform == Instagram && g.PageID != "" {
			linkedPage = &g.PageID
		}
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			row, err = q.CreateAccount(ctx, socialdb.CreateAccountParams{
				Platform: string(g.Platform), ExternalID: g.ExternalID, Name: g.Name, AccessToken: sealed, ConnectedBy: userID,
				LinkedPageID: linkedPage,
			})
		case err == nil:
			row, err = q.ReconnectAccount(ctx, socialdb.ReconnectAccountParams{
				ID: existing.ID, Name: g.Name, AccessToken: sealed, ConnectedBy: userID, LinkedPageID: linkedPage,
			})
		}
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "social_accounts_connected_once" {
		return row, errTaken
	}
	return row, err
}

// queueHistory queues the import of a Facebook Page's earlier
// conversations (decision 0039), in the connect's own transaction, the
// first time the Page is connected, and again if an import failed. It
// returns the account as it now is.
func (s *Service) queueHistory(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, row socialdb.SocialAccount) (socialdb.SocialAccount, error) {
	if Platform(row.Platform) != Facebook {
		return row, nil
	}
	started, err := socialdb.New(tx).StartHistoryImport(ctx, row.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, nil
	}
	if err != nil {
		return row, err
	}
	if _, err := s.inserter.InsertTx(ctx, tx, HistoryArgs{TenantID: tenantID, AccountID: row.ID}, nil); err != nil {
		return row, err
	}
	return started, nil
}

// Disconnect forgets an account's token and stops taking its messages.
// Its conversations stay. A job then unsubscribes its Page from Meta's
// webhook, unless the Page is still in use (UnsubscribeWorker).
func (s *Service) Disconnect(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.SocialManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.DisconnectAccount(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			// Already disconnected is done; never there is not found.
			_, err = q.GetAccount(ctx, id)
			return notFoundIfNoRows(err)
		}
		if err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, UnsubscribeArgs{TenantID: m.Tenant.ID, AccountID: row.ID}, nil); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_account.disconnected",
			EntityType: "social_account", EntityID: row.ID, Metadata: map[string]any{"platform": row.Platform},
		})
	})
	return wrap("disconnecting an account", err)
}

func toAccount(r socialdb.SocialAccount) Account {
	a := Account{
		ID: r.ID, Platform: Platform(r.Platform), ExternalID: r.ExternalID, Name: r.Name, Status: AccountStatus(r.Status),
		ConnectedBy: r.ConnectedBy, ConnectedAt: r.ConnectedAt, DisconnectedAt: r.DisconnectedAt,
		NeedsReconnectSince: r.NeedsReconnectSince, HistoryImportedAt: r.HistoryImportedAt,
		HistoryConversations: int(r.HistoryConversations), HistoryMessages: int(r.HistoryMessages),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.HistoryImport != nil {
		h := HistoryState(*r.HistoryImport)
		a.History = &h
	}
	return a
}
