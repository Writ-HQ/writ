package payments

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func toAccount(a paymentsdb.PaymentAccount) Account {
	out := Account{Status: Onboarding, DetailsSubmitted: a.DetailsSubmitted, ChargesEnabled: a.ChargesEnabled}
	if a.ChargesEnabled {
		out.Status = Active
	}
	at, by := a.CreatedAt, a.ConnectedBy
	out.ConnectedAt, out.ConnectedBy = &at, &by
	return out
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

// GetAccount returns the workspace's Stripe account, as Writ last heard.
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

// returnURL is the web app's payment settings, where Stripe sends the
// owner back (step "return") or for a new link (step "refresh").
func (s *Service) returnURL(locale, step string) string {
	return s.opts.WebURL + "/" + locale + "/app/settings/payments?stripe=" + step
}

// StartOnboarding makes the workspace's Stripe account the first time,
// and returns a link to Stripe's pages to set it up.
func (s *Service) StartOnboarding(ctx context.Context, user auth.User, m tenants.Membership, locale string) (string, error) {
	if err := allowed(m, tenants.PaymentManage); err != nil {
		return "", err
	}
	if s.opts.Provider == nil {
		return "", ErrOff
	}
	if locale != "en" && locale != "fr" {
		return "", invalid("locale", "locale must be en or fr")
	}
	var account *paymentsdb.PaymentAccount
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		account, err = connected(ctx, tx)
		return err
	})
	if err != nil {
		return "", wrap("reading the account", err)
	}
	if account == nil {
		// Stripe is called outside any transaction. Two owners at once
		// make two accounts; the second is refused by the database and
		// the first is used.
		id, err := s.opts.Provider.CreateAccount(ctx, "")
		if err != nil {
			return "", err
		}
		err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
			a, err := paymentsdb.New(tx).CreateAccount(ctx, paymentsdb.CreateAccountParams{ProviderAccountID: id, ConnectedBy: user.ID})
			if err != nil {
				return err
			}
			account = &a
			return audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "payment_account.connected",
				EntityType: "payment_account", EntityID: a.ID,
			})
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
				var err error
				account, err = connected(ctx, tx)
				return err
			})
		}
		if err != nil {
			return "", wrap("keeping the account", err)
		}
		if account == nil {
			return "", wrap("keeping the account", errors.New("no account after making one"))
		}
	}
	return s.opts.Provider.OnboardingLink(ctx, account.ProviderAccountID, s.returnURL(locale, "refresh"), s.returnURL(locale, "return"))
}

// RefreshAccount asks Stripe whether the account can take payments now.
func (s *Service) RefreshAccount(ctx context.Context, user auth.User, m tenants.Membership) (Account, error) {
	if err := allowed(m, tenants.PaymentManage); err != nil {
		return Account{}, err
	}
	if s.opts.Provider == nil {
		return Account{}, ErrOff
	}
	var account *paymentsdb.PaymentAccount
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		account, err = connected(ctx, tx)
		return err
	})
	if err != nil {
		return Account{}, wrap("reading the account", err)
	}
	if account == nil {
		return Account{}, ErrNotConnected
	}
	state, err := s.opts.Provider.Account(ctx, account.ProviderAccountID)
	if err != nil {
		return Account{}, err
	}
	var out Account
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		a, err := paymentsdb.New(tx).SetAccountState(ctx, paymentsdb.SetAccountStateParams{
			ID: account.ID, DetailsSubmitted: state.DetailsSubmitted, ChargesEnabled: state.ChargesEnabled,
		})
		out = toAccount(a)
		return err
	})
	return out, wrap("keeping the account's state", err)
}

// Disconnect stops making payment links for the account. The Stripe
// account is the workspace's, and stays as it is.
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
	if in.Kind != OneOff && in.Kind != Monthly {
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

// CreatePayment makes a payment link.
func (s *Service) CreatePayment(ctx context.Context, user auth.User, m tenants.Membership, in PaymentInput) (Payment, error) {
	if err := allowed(m, tenants.PaymentRequest); err != nil {
		return Payment{}, err
	}
	if err := checkInput(&in); err != nil {
		return Payment{}, err
	}
	if s.opts.Provider == nil {
		return Payment{}, ErrOff
	}
	var account *paymentsdb.PaymentAccount
	email := ""
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		if account, err = connected(ctx, tx); err != nil {
			return err
		}
		if in.PersonID == nil {
			return nil
		}
		found, err := contacts.EmailableByID(ctx, tx, []uuid.UUID{*in.PersonID})
		if err != nil {
			return err
		}
		if len(found) != 1 {
			return invalid("person_id", "person_id is not a person in this workspace")
		}
		email = found[0].Email
		return nil
	})
	if err != nil {
		return Payment{}, wrap("asking for a payment", err)
	}
	if account == nil || !account.ChargesEnabled {
		return Payment{}, ErrNotReady
	}
	id := uuid.Must(uuid.NewV7())
	expires := s.now().Add(CheckoutLifetime - 5*time.Minute) // a little inside Stripe's limit
	session, err := s.opts.Provider.CreateCheckout(ctx, account.ProviderAccountID, Checkout{
		PaymentID: id, Kind: in.Kind, AmountCents: in.AmountCents, Description: in.Description, Email: email,
		Language:   in.Language,
		SuccessURL: s.opts.WebURL + "/" + in.Language + "/payments/thanks?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:  s.opts.WebURL + "/" + in.Language + "/payments/cancelled",
		ExpiresAt:  expires,
	})
	if err != nil {
		return Payment{}, err
	}
	var out Payment
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		person := uuid.NullUUID{}
		if in.PersonID != nil {
			person = uuid.NullUUID{UUID: *in.PersonID, Valid: true}
		}
		if _, err := q.CreatePayment(ctx, paymentsdb.CreatePaymentParams{
			ID: id, AccountID: account.ID, PersonID: person, Kind: string(in.Kind), AmountCents: in.AmountCents,
			Description: in.Description, CheckoutSessionID: &session.ID, CheckoutUrl: &session.URL, ExpiresAt: &expires,
			RequestedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
			PurposeKind: purposeKind(in.Purpose), PurposeID: purposeID(in.Purpose),
		}); err != nil {
			return err
		}
		row, err := q.GetPayment(ctx, id)
		if err != nil {
			return err
		}
		out = toPayment(paymentsdb.ListPaymentsRow(row))
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "payment.requested", EntityType: "payment", EntityID: id,
			Metadata: map[string]any{"kind": in.Kind, "amount_cents": in.AmountCents},
		})
	})
	return out, wrap("keeping the payment", err)
}

func toPayment(r paymentsdb.ListPaymentsRow) Payment {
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
		out = toPayment(paymentsdb.ListPaymentsRow(row))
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
		out[i] = toPayment(r)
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
