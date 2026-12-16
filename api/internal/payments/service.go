package payments

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func toAccount(a paymentsdb.PaymentAccount) Account {
	at, by := a.CreatedAt, a.ConnectedBy
	return Account{Status: Active, TokenHint: a.TokenHint, ConnectedAt: &at, ConnectedBy: &by}
}

func connected(ctx context.Context, tx pgx.Tx) (*paymentsdb.PaymentAccount, error) {
	a, err := paymentsdb.New(tx).GetConnectedAccount(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// GetAccount returns the workspace's Helcim account.
func (s *Service) GetAccount(ctx context.Context, user auth.User, m tenants.Membership) (Account, error) {
	if err := allowed(m, tenants.PaymentRead); err != nil {
		return Account{}, err
	}
	out := Account{Status: NotConnected}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		a, err := connected(ctx, tx)
		if a != nil {
			out = toAccount(*a)
		}
		return err
	})
	return out, wrap("reading the account", err)
}

// tokenShape is what an API token may look like: Helcim's are letters,
// digits and a few signs.
var tokenShape = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{16,500}$`)

// ConnectAccount checks a Helcim API token made in the workspace's own
// account and keeps it sealed, in place of any token kept before.
func (s *Service) ConnectAccount(ctx context.Context, user auth.User, m tenants.Membership, token string) (Account, error) {
	if err := allowed(m, tenants.PaymentManage); err != nil {
		return Account{}, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return Account{}, &InvalidError{Field: "token", Message: "token is required", Required: true}
	}
	if !tokenShape.MatchString(token) {
		return Account{}, invalid("token", "token must be a Helcim API token")
	}
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return Account{}, ErrOff
	}
	if err := s.opts.Provider.Check(ctx, token); err != nil {
		if errors.Is(err, ErrTokenRefused) {
			return Account{}, invalid("token", "Helcim did not accept this token")
		}
		return Account{}, err
	}
	var out Account
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		replaced, err := q.DisconnectAccount(ctx)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		sealed, err := s.opts.Sealer.Seal(token, m.Tenant.ID, id)
		if err != nil {
			return err
		}
		hint := token[len(token)-4:]
		a, err := q.ConnectAccount(ctx, paymentsdb.ConnectAccountParams{ID: id, TokenSealed: sealed, TokenHint: &hint, ConnectedBy: user.ID})
		if err != nil {
			return err
		}
		out = toAccount(a)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "payment_account.connected",
			EntityType: "payment_account", EntityID: a.ID, Metadata: map[string]any{"replaced": replaced > 0},
		})
	})
	return out, wrap("keeping the account", err)
}

// Disconnect forgets the workspace's token: no payment link can be paid
// until one is connected again. The Helcim account is the workspace's,
// and stays as it is.
func (s *Service) Disconnect(ctx context.Context, user auth.User, m tenants.Membership) error {
	if err := allowed(m, tenants.PaymentManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		a, err := connected(ctx, tx)
		if err != nil {
			return err
		}
		if a == nil {
			return ErrNotFound
		}
		if _, err := paymentsdb.New(tx).DisconnectAccount(ctx); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "payment_account.disconnected",
			EntityType: "payment_account", EntityID: a.ID,
		})
	})
	return wrap("disconnecting the account", err)
}

// checkInput trims and checks a payment asked for.
func checkInput(in *PaymentInput) error {
	if in.AmountCents < MinAmountCents || in.AmountCents > MaxAmountCents {
		return invalid("amount_cents", "amount_cents must be from 100 to 10000000")
	}
	switch in.Kind {
	case OneOff, Monthly:
	default:
		return invalid("kind", "kind must be one_off or monthly")
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" {
		return &InvalidError{Field: "description", Message: "description is required", Required: true}
	}
	if utf8.RuneCountInString(in.Description) > MaxDescription || strings.ContainsAny(in.Description, "\r\n") ||
		!utf8.ValidString(in.Description) {
		return invalid("description", "description must be one line of at most 200 characters")
	}
	switch in.Language {
	case "":
		in.Language = "en"
	case "en", "fr":
	default:
		return invalid("language", "language must be en or fr")
	}
	return nil
}

// CreatePayment makes a payment link, open for LinkLifetime.
func (s *Service) CreatePayment(ctx context.Context, user auth.User, m tenants.Membership, in PaymentInput) (Payment, error) {
	if err := allowed(m, tenants.PaymentRequest); err != nil {
		return Payment{}, err
	}
	if err := checkInput(&in); err != nil {
		return Payment{}, err
	}
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return Payment{}, ErrOff
	}
	var out Payment
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		account, err := connected(ctx, tx)
		if err != nil {
			return err
		}
		if account == nil {
			return ErrNotReady
		}
		person := uuid.NullUUID{}
		if in.PersonID != nil {
			found, err := contacts.Names(ctx, tx, []uuid.UUID{*in.PersonID})
			if err != nil {
				return err
			}
			if len(found) != 1 {
				return invalid("person_id", "person_id is not a person in this workspace")
			}
			person = uuid.NullUUID{UUID: *in.PersonID, Valid: true}
		}
		id := uuid.Must(uuid.NewV7())
		expires := s.now().Add(LinkLifetime).UTC().Truncate(time.Microsecond)
		q := paymentsdb.New(tx)
		if _, err := q.CreatePayment(ctx, paymentsdb.CreatePaymentParams{
			ID: id, AccountID: account.ID, PersonID: person, Kind: string(in.Kind), AmountCents: in.AmountCents,
			Description: in.Description, Language: in.Language, ExpiresAt: &expires,
			RequestedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
			PurposeKind: purposeKind(in.Purpose), PurposeID: purposeID(in.Purpose),
		}); err != nil {
			return err
		}
		row, err := q.GetPayment(ctx, id)
		if err != nil {
			return err
		}
		out = s.toPayment(m.Tenant.ID, paymentsdb.ListPaymentsRow(row))
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "payment.requested", EntityType: "payment", EntityID: id,
			Metadata: map[string]any{"kind": in.Kind, "amount_cents": in.AmountCents},
		})
	})
	return out, wrap("asking for a payment", err)
}

// LinkURL is a payment's link on the web app: the token after "#", so it
// is not sent to any server with the page.
func (s *Service) LinkURL(tenantID, paymentID uuid.UUID, language string) string {
	return s.opts.WebURL + "/" + language + "/pay#" + s.opts.Sealer.LinkToken(tenantID, paymentID)
}

// expired reports whether an open Helcim payment's link has run out.
// Stripe kept its own payments' status.
func (s *Service) expired(provider, status string, expiresAt *time.Time) bool {
	return provider == providerHelcim && status == string(Open) && expiresAt != nil && !s.now().Before(*expiresAt)
}

// providerHelcim is payments.provider for payments taken through Helcim.
const providerHelcim = "helcim"

// toPayment is a payment as the team sees it: an open Helcim payment
// whose 24 hours are over is expired, and one still open carries its
// link.
func (s *Service) toPayment(tenantID uuid.UUID, r paymentsdb.ListPaymentsRow) Payment {
	p := Payment{
		ID: r.ID, Kind: Kind(r.Kind), AmountCents: r.AmountCents, Currency: r.Currency, Description: r.Description,
		Status: Status(r.Status), RefundedCents: r.RefundedCents, PayerName: r.PayerName, PayerEmail: r.PayerEmail,
		CheckoutURL: r.CheckoutUrl, ExpiresAt: r.ExpiresAt, PaidAt: r.PaidAt, SubscriptionStatus: r.SubscriptionStatus,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.PersonID.Valid {
		p.PersonID = &r.PersonID.UUID
	}
	if r.RequestedBy.Valid {
		p.RequestedBy = &r.RequestedBy.UUID
	}
	if r.PurposeKind != nil && r.PurposeID.Valid {
		p.Purpose = &Purpose{Kind: PurposeKind(*r.PurposeKind), ID: r.PurposeID.UUID}
	}
	if r.Provider == providerHelcim {
		p.Stoppable = r.SubscriptionStatus != nil && (*r.SubscriptionStatus == subStarting || *r.SubscriptionStatus == subActive)
		p.CheckoutURL = nil
		switch {
		case s.expired(r.Provider, r.Status, r.ExpiresAt):
			p.Status = Expired
		case r.Status == string(Open) && s.opts.Sealer != nil:
			link := s.LinkURL(tenantID, r.ID, r.Language)
			p.CheckoutURL = &link
		}
	}
	return p
}

func purposeKind(p *Purpose) *string {
	if p == nil {
		return nil
	}
	k := string(p.Kind)
	return &k
}

func purposeID(p *Purpose) uuid.NullUUID {
	if p == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: p.ID, Valid: true}
}

// GetPayment returns one payment.
func (s *Service) GetPayment(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Payment, error) {
	if err := allowed(m, tenants.PaymentRead); err != nil {
		return Payment{}, err
	}
	var out Payment
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := paymentsdb.New(tx).GetPayment(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		out = s.toPayment(m.Tenant.ID, paymentsdb.ListPaymentsRow(row))
		return err
	})
	return out, wrap("reading a payment", err)
}

// ListPayments lists payments, newest first; with personID, theirs.
func (s *Service) ListPayments(ctx context.Context, user auth.User, m tenants.Membership, personID *uuid.UUID, cursor string, limit int) ([]Payment, string, error) {
	if err := allowed(m, tenants.PaymentRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	limit = pageSize(limit)
	var rows []paymentsdb.ListPaymentsRow
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		p := uuid.NullUUID{}
		if personID != nil {
			p = uuid.NullUUID{UUID: *personID, Valid: true}
		}
		var err error
		rows, err = paymentsdb.New(tx).ListPayments(ctx, paymentsdb.ListPaymentsParams{
			PersonID: p, After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		return err
	})
	if err != nil {
		return nil, "", wrap("listing payments", err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1].ID)
	}
	out := make([]Payment, len(rows))
	for i, r := range rows {
		out[i] = s.toPayment(m.Tenant.ID, r)
	}
	return out, next, nil
}

// Cursors are the last payment's id, opaque to clients.
func encodeCursor(id uuid.UUID) string { return base64.RawURLEncoding.EncodeToString(id[:]) }

func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != 16 {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}
