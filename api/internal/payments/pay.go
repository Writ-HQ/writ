package payments

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/helcim"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the payment page (decision 0088). No one signs in: the
// link's token names the workspace and the payment, and is checked by its
// MAC, so the page works inside that workspace as Writ itself
// (database.WithSystem). A payer starts an attempt, which Helcim's form
// pays; the page then sends the transaction's id, and Writ reads the
// transaction back from Helcim with the workspace's token before it
// records anything. If the page is closed first, the job payments.check
// finds the transaction by the attempt's invoice number.

// LinkStatus is whether a link can be paid.
type LinkStatus string

// The link statuses.
const (
	LinkOpen    LinkStatus = "open"
	LinkPaid    LinkStatus = "paid"
	LinkExpired LinkStatus = "expired"
)

// Link is what the payment page shows.
type Link struct {
	WorkspaceName string
	Description   string
	AmountCents   int64
	Currency      string
	// Kind is OneOff or Monthly: a monthly link's first month.
	Kind   Kind
	Status LinkStatus
	// AsksPayer is true for a link not for a known person: the page asks
	// the payer's name and email.
	AsksPayer bool
	Language  string
}

// Attempt is an attempt to pay, for Helcim's form.
type Attempt struct {
	ID            uuid.UUID
	CheckoutToken string
	StandIn       bool
	ExpiresAt     time.Time
}

// Payer is who pays a link not for a known person.
type Payer struct {
	Name  string
	Email string
}

// attemptGrace is how long before an attempt began its transaction may
// say it was made: Helcim's clock, in Mountain time to the second, is not
// Writ's.
const attemptGrace = 10 * time.Minute

// link reads the payment a token names, inside its workspace.
func (s *Service) link(token string) (tenantID, paymentID uuid.UUID, err error) {
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return uuid.Nil, uuid.Nil, ErrNotFound
	}
	return s.opts.Sealer.ParseLink(token)
}

// linkState is a payment as the page sees it, read in its workspace.
type linkState struct {
	payment paymentsdb.Payment
	account *paymentsdb.PaymentAccount
	link    Link
}

func (s *Service) readLink(ctx context.Context, tx pgx.Tx, paymentID uuid.UUID, forUpdate bool) (linkState, error) {
	q := paymentsdb.New(tx)
	var p paymentsdb.Payment
	var err error
	if forUpdate {
		p, err = q.GetPaymentForUpdate(ctx, paymentID)
	} else {
		var row paymentsdb.GetPaymentRow
		row, err = q.GetPayment(ctx, paymentID)
		p = paymentsdb.Payment{
			ID: row.ID, Kind: row.Kind, AmountCents: row.AmountCents, Currency: row.Currency, Description: row.Description,
			Status: row.Status, PersonID: row.PersonID, ExpiresAt: row.ExpiresAt, Provider: row.Provider, Language: row.Language,
			PurposeKind: row.PurposeKind, PurposeID: row.PurposeID,
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return linkState{}, ErrNotFound
	}
	if err != nil {
		return linkState{}, err
	}
	if p.Provider != providerHelcim {
		return linkState{}, ErrNotFound
	}
	name, err := tenants.CurrentTenantName(ctx, tx)
	if err != nil {
		return linkState{}, err
	}
	billing, err := tenants.BillingOf(ctx, tx)
	if err != nil {
		return linkState{}, err
	}
	account, err := connected(ctx, tx)
	if err != nil {
		return linkState{}, err
	}
	out := linkState{payment: p, account: account, link: Link{
		WorkspaceName: name, Description: p.Description, AmountCents: p.AmountCents, Currency: p.Currency, Kind: Kind(p.Kind),
		AsksPayer: !p.PersonID.Valid, Language: p.Language, Status: LinkExpired,
	}}
	switch {
	case p.Status == string(Paid):
		out.link.Status = LinkPaid
	case p.Status == string(Open) && !s.expired(p.Provider, p.Status, p.ExpiresAt) && account != nil && !billing.Suspended():
		out.link.Status = LinkOpen
	}
	return out, nil
}

// PreviewLink returns what a payment link is for.
func (s *Service) PreviewLink(ctx context.Context, token string) (Link, error) {
	tenantID, paymentID, err := s.link(token)
	if err != nil {
		return Link{}, err
	}
	var out Link
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		st, err := s.readLink(ctx, tx, paymentID, false)
		out = st.link
		return err
	})
	return out, wrap("reading a payment link", err)
}

// checkPayer trims and checks who is paying.
func checkPayer(p *Payer) error {
	p.Name, p.Email = strings.TrimSpace(p.Name), strings.TrimSpace(p.Email)
	if utf8.RuneCountInString(p.Name) > MaxPayerName || !utf8.ValidString(p.Name) || strings.ContainsAny(p.Name, "\r\n") {
		return invalid("payer_name", "payer_name must be one line of at most 300 characters")
	}
	if p.Email == "" {
		return &InvalidError{Field: "payer_email", Message: "payer_email is required", Required: true}
	}
	addr, err := mail.ParseAddress(p.Email)
	if err != nil || addr.Address != p.Email || len(p.Email) > MaxPayerEmail || !strings.Contains(p.Email, "@") {
		return invalid("payer_email", "payer_email must be an email address")
	}
	return nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// invoiceNumber is an attempt's number on Helcim's invoice: from the
// random part of its id.
func invoiceNumber(id uuid.UUID) string {
	return "WRIT-" + strings.ToUpper(hex.EncodeToString(id[10:16]))
}

// accountToken opens the token to read an attempt's transaction with:
// its account's, or, once that was replaced, the workspace's account now
// (a token made again in the same Helcim account). Empty when the
// workspace has none.
func (s *Service) accountToken(ctx context.Context, tx pgx.Tx, tenantID, accountID uuid.UUID) (string, error) {
	_, token, err := s.accountFor(ctx, tx, tenantID, accountID)
	return token, err
}

// accountFor is accountToken with the account whose token it is.
func (s *Service) accountFor(ctx context.Context, tx pgx.Tx, tenantID, accountID uuid.UUID) (paymentsdb.PaymentAccount, string, error) {
	q := paymentsdb.New(tx)
	a, err := q.GetAccount(ctx, accountID)
	if err != nil {
		return a, "", err
	}
	if a.TokenSealed == nil {
		now, err := connected(ctx, tx)
		if err != nil || now == nil {
			return a, "", err
		}
		a = *now
	}
	token, err := s.opts.Sealer.Open(a.TokenSealed, tenantID, a.ID)
	return a, token, err
}

// StartCheckout starts an attempt to pay a link: Writ keeps it, with the
// job that looks for its transaction if the page is closed, and asks
// Helcim for its form.
func (s *Service) StartCheckout(ctx context.Context, token string, payer Payer) (Attempt, error) {
	tenantID, paymentID, err := s.link(token)
	if err != nil {
		return Attempt{}, err
	}
	var attempt paymentsdb.PaymentCheckout
	var payment paymentsdb.Payment
	var helcimToken string
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		st, err := s.readLink(ctx, tx, paymentID, true)
		if err != nil {
			return err
		}
		if st.link.Status != LinkOpen {
			return ErrClosed
		}
		payment = st.payment
		var name, email *string
		if !payment.PersonID.Valid {
			if err := checkPayer(&payer); err != nil {
				return err
			}
			name, email = optional(payer.Name), optional(payer.Email)
		}
		if helcimToken, err = s.opts.Sealer.Open(st.account.TokenSealed, tenantID, st.account.ID); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if attempt, err = paymentsdb.New(tx).InsertCheckout(ctx, paymentsdb.InsertCheckoutParams{
			ID: id, PaymentID: payment.ID, AccountID: st.account.ID, InvoiceNumber: invoiceNumber(id),
			PayerName: name, PayerEmail: email, ExpiresAt: s.now().Add(AttemptLifetime).UTC().Truncate(time.Microsecond),
		}); err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, CheckArgs{TenantID: tenantID, CheckoutID: id}, checkFirstOpts(s.now()))
		return err
	})
	if err != nil {
		return Attempt{}, wrap("starting a payment", err)
	}
	purchase := Purchase{
		AmountCents: payment.AmountCents, Description: payment.Description, InvoiceNumber: attempt.InvoiceNumber,
		Language: payment.Language,
	}
	if Kind(payment.Kind) == Monthly {
		// Helcim keeps the card on a customer of the attempt's own, for
		// the later months (decision 0089).
		purchase.CustomerCode = attempt.InvoiceNumber
		if attempt.PayerName != nil {
			purchase.PayerName = *attempt.PayerName
		}
	}
	checkout, err := s.opts.Provider.StartPurchase(ctx, helcimToken, purchase)
	if err != nil {
		closeErr := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
			_, err := paymentsdb.New(tx).CloseCheckout(ctx, attempt.ID)
			return err
		})
		return Attempt{}, errors.Join(err, wrap("closing an attempt Helcim refused", closeErr))
	}
	_, standIn := s.opts.Provider.(*StandIn)
	return Attempt{ID: attempt.ID, CheckoutToken: checkout, StandIn: standIn, ExpiresAt: attempt.ExpiresAt}, nil
}

// holdsUp reports whether a transaction is the payment of an attempt: an
// approved purchase in Canadian dollars, of the amount, on the attempt's
// invoice, made after it began.
func holdsUp(t helcim.Transaction, attempt paymentsdb.PaymentCheckout, amountCents int64) bool {
	cents, ok := t.Cents()
	return t.Approved() && strings.EqualFold(t.Type, "purchase") && strings.EqualFold(t.Currency, "CAD") &&
		ok && cents == amountCents && t.InvoiceNumber == attempt.InvoiceNumber &&
		!t.Created.IsZero() && t.Created.After(attempt.CreatedAt.Add(-attemptGrace)) &&
		helcim.IDShape.MatchString(t.ID)
}

// FinishCheckout records the payment of an attempt, once Helcim says the
// transaction the page sent holds up. Finishing an attempt again answers
// as the first time did.
func (s *Service) FinishCheckout(ctx context.Context, token string, attemptID uuid.UUID, transactionID string) (Link, error) {
	tenantID, paymentID, err := s.link(token)
	if err != nil {
		return Link{}, err
	}
	if !helcim.IDShape.MatchString(transactionID) {
		return Link{}, ErrCheckoutFailed
	}
	var attempt paymentsdb.PaymentCheckout
	var st linkState
	var helcimToken string
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		if st, err = s.readLink(ctx, tx, paymentID, false); err != nil {
			return err
		}
		attempt, err = paymentsdb.New(tx).GetCheckout(ctx, attemptID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && attempt.PaymentID != paymentID) {
			return ErrNotFound
		}
		if err != nil || attempt.FinishedAt != nil || attempt.ClosedAt != nil {
			return err
		}
		helcimToken, err = s.accountToken(ctx, tx, tenantID, attempt.AccountID)
		return err
	})
	if err != nil {
		return Link{}, wrap("finishing a payment", err)
	}
	switch {
	case attempt.FinishedAt != nil && attempt.TransactionID != nil && *attempt.TransactionID == transactionID:
		return st.link, nil
	case attempt.FinishedAt != nil, attempt.ClosedAt != nil, helcimToken == "":
		return Link{}, ErrCheckoutFailed
	}
	t, err := s.opts.Provider.Transaction(ctx, helcimToken, transactionID)
	if errors.Is(err, errNoTransaction) {
		return Link{}, ErrCheckoutFailed
	}
	if err != nil {
		return Link{}, err
	}
	if t.ID != transactionID || !holdsUp(t, attempt, st.payment.AmountCents) {
		return Link{}, ErrCheckoutFailed
	}
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		if err := s.complete(ctx, tx, tenantID, attempt.ID, t); err != nil {
			return err
		}
		st, err = s.readLink(ctx, tx, paymentID, false)
		return err
	})
	if err != nil {
		return Link{}, wrap("recording a payment", err)
	}
	return st.link, nil
}

// complete records that an attempt was paid by a transaction, which must
// already hold up: the payment is paid, the payer linked or added (with
// no consent), the other attempts closed, and whoever asked for it told.
// A monthly payment's later months start (startMonthly). It is a no-op
// for an attempt finished or closed before.
func (s *Service) complete(ctx context.Context, tx pgx.Tx, tenantID, attemptID uuid.UUID, t helcim.Transaction) error {
	transactionID := t.ID
	q := paymentsdb.New(tx)
	attempt, err := q.GetCheckoutForUpdate(ctx, attemptID)
	if err != nil {
		return err
	}
	if attempt.FinishedAt != nil || attempt.ClosedAt != nil {
		return nil
	}
	payment, err := q.GetPaymentForUpdate(ctx, attempt.PaymentID)
	if err != nil {
		return err
	}
	if _, err := q.FinishCheckout(ctx, paymentsdb.FinishCheckoutParams{TransactionID: &transactionID, ID: attempt.ID}); err != nil {
		return err
	}
	if payment.Status != string(Open) {
		// Paid already, by another attempt in another tab: the second
		// payment is in the workspace's Helcim account, to refund there.
		slog.WarnContext(ctx, "payments: a payment link was paid twice", "tenant_id", tenantID, "payment_id", payment.ID)
		return nil
	}
	person := payment.PersonID
	var name, email *string
	if !person.Valid && attempt.PayerEmail != nil {
		name, email = attempt.PayerName, attempt.PayerEmail
		n := ""
		if name != nil {
			n = *name
		}
		id, _, err := contacts.AddPayer(ctx, tx, n, *email)
		if err != nil {
			return err
		}
		if id != uuid.Nil {
			person = uuid.NullUUID{UUID: id, Valid: true}
		}
	}
	subscription := uuid.NullUUID{}
	if Kind(payment.Kind) == Monthly {
		id, err := s.startMonthly(ctx, tx, tenantID, payment, person, t.CustomerCode)
		if err != nil {
			return err
		}
		subscription = uuid.NullUUID{UUID: id, Valid: true}
	}
	n, err := q.PayPayment(ctx, paymentsdb.PayPaymentParams{
		TransactionID: &transactionID, PersonID: person, PayerName: name, PayerEmail: email, SubscriptionID: subscription,
		ID: payment.ID,
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrCheckoutFailed // a transaction another payment recorded
	}
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("payments: an open payment was not paid")
	}
	if err := q.CloseOpenCheckouts(ctx, payment.ID); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: "payment.received", EntityType: "payment", EntityID: payment.ID,
		Metadata: map[string]any{"kind": payment.Kind, "amount_cents": payment.AmountCents},
	}); err != nil {
		return err
	}
	if s.onPaid == nil || payment.PurposeKind == nil || !payment.PurposeID.Valid {
		return nil
	}
	return s.onPaid(ctx, tx, tenantID, PaidPayment{
		PaymentID: payment.ID, Kind: Kind(payment.Kind), AmountCents: payment.AmountCents,
		Purpose: Purpose{Kind: PurposeKind(*payment.PurposeKind), ID: payment.PurposeID.UUID},
	})
}
