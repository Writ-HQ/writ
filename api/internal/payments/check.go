package payments

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// CheckArgs is a job to look for the transaction of an attempt to pay, in
// case the payer's page closed before it finished (decision 0088). It
// carries ids only.
type CheckArgs struct {
	TenantID   uuid.UUID `json:"tenant_id"`
	CheckoutID uuid.UUID `json:"checkout_id"`
}

// Kind names the job.
func (CheckArgs) Kind() string { return "payments.check" }

// The job first looks checkFirst after the attempt begins, then every
// checkEvery until the attempt is checkUntil old (its 60 minutes and a
// little more), and then closes it.
const (
	checkFirst = 10 * time.Minute
	checkEvery = 15 * time.Minute
	checkUntil = AttemptLifetime + 15*time.Minute
)

// checkFirstOpts schedules the first look.
func checkFirstOpts(now time.Time) *river.InsertOpts {
	return &river.InsertOpts{ScheduledAt: now.Add(checkFirst)}
}

// CheckWorker looks for an attempt's transaction by its invoice number,
// with the workspace's token, and records the payment if one holds up.
type CheckWorker struct {
	river.WorkerDefaults[CheckArgs]
	Service *Service
}

// Work looks once; it snoozes while the attempt can still be paid.
func (w *CheckWorker) Work(ctx context.Context, job *river.Job[CheckArgs]) error {
	s := w.Service
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return nil
	}
	tenantID := job.Args.TenantID
	var attempt paymentsdb.PaymentCheckout
	var amountCents int64
	var token string
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		var err error
		attempt, err = q.GetCheckout(ctx, job.Args.CheckoutID)
		if err != nil || attempt.FinishedAt != nil || attempt.ClosedAt != nil {
			return err
		}
		payment, err := q.GetPayment(ctx, attempt.PaymentID)
		if err != nil {
			return err
		}
		amountCents = payment.AmountCents
		token, err = s.accountToken(ctx, tx, tenantID, attempt.AccountID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("reading an attempt", err)
	}
	if attempt.FinishedAt != nil || attempt.ClosedAt != nil {
		return nil
	}
	if token != "" {
		list, err := s.opts.Provider.TransactionsByInvoice(ctx, token, attempt.InvoiceNumber)
		if err != nil {
			return err
		}
		for _, t := range list {
			if holdsUp(t, attempt, amountCents) {
				return wrap("recording a payment", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
					return s.complete(ctx, tx, tenantID, attempt.ID, t.ID)
				}))
			}
		}
		if s.now().Before(attempt.CreatedAt.Add(checkUntil)) {
			return river.JobSnooze(checkEvery)
		}
	}
	// Too old to be paid now, or no token to look with: the payer's
	// details go.
	return wrap("closing an attempt", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		_, err := paymentsdb.New(tx).CloseCheckout(ctx, attempt.ID)
		return err
	}))
}
