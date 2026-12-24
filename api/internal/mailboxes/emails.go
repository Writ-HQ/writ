package mailboxes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/mailboxes/mailboxesdb"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// One-to-one email (decision 0086, part 3): a person writes to one of
// someone's addresses, and a job sends it from the writer's own mailbox,
// never from Writ's address. Once sent it is an email activity on the
// person's timeline, and an email_sent entry in the case's history when
// it is about a case.

const (
	// MaxSubject is an activity's summary, which holds the subject once
	// sent.
	MaxSubject = activities.MaxSummaryRunes
	// MaxText is an activity's details, which hold the text once sent.
	MaxText = activities.MaxDetailsRunes
	// EmailsKept is how long an email that went or failed is kept.
	EmailsKept = 30 * 24 * time.Hour
	// pendingShown is how many emails not sent the writer sees on a
	// person's page.
	pendingShown = 20
	// emailTries is how many times an email is tried when it fails for a
	// reason that may pass, before it is marked failed.
	emailTries = 5
)

var (
	// ErrMailboxRequired means the writer has no connected mailbox.
	ErrMailboxRequired = errors.New("mailboxes: no mailbox connected")
	// ErrNeedsReconnect means the mailbox's provider refused its password.
	ErrNeedsReconnect = errors.New("mailboxes: the mailbox needs connecting again")
	// ErrNotFound means the person is not live in the workspace.
	ErrNotFound = errors.New("mailboxes: no such person")
)

// Email statuses and failures, as the database and the API name them.
const (
	StatusQueued  = "queued"
	StatusWaiting = "waiting"
	StatusSending = "sending"
	StatusSent    = "sent"
	StatusFailed  = "failed"

	FailureNeedsReconnect = "mailbox_needs_reconnect"
	FailureDisconnected   = "mailbox_disconnected"
	FailureRecipient      = "recipient_refused"
	FailureSender         = "sender_refused"
	FailureReadOnly       = "read_only"
	FailurePersonGone     = "person_gone"
	FailureAddressGone    = "address_gone"
	FailureUncertain      = "uncertain"
	FailureOther          = "failed"
	FailureAgencyGone     = "agency_gone"
)

// Write is an email as written.
type Write struct {
	To      string
	Subject string
	Text    string
	CaseID  uuid.UUID // uuid.Nil when it is about no case
	// AgencyID, when set, sends it to that agency on the workspace's list
	// (decision 0098) instead of the person, about CaseID, which it needs;
	// To is then the agency's address.
	AgencyID uuid.UUID
}

// Email is an email written from someone's own mailbox. A sent one keeps
// no address, subject or text: the timeline holds them.
type Email struct {
	ID        uuid.UUID
	PersonID  uuid.UUID
	CaseID    *uuid.UUID
	To        string
	Subject   string
	Status    string
	Failure   *string
	SendAfter *time.Time
	SentAt    *time.Time
	CreatedAt time.Time
}

// EmailArgs is the job that sends one email from its writer's mailbox. It
// carries ids only.
type EmailArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	UserID   uuid.UUID `json:"user_id"`
	EmailID  uuid.UUID `json:"email_id"`
}

// Kind is the job's name.
func (EmailArgs) Kind() string { return "mailbox.email" }

// SendEmail checks the email and queues it to go from the caller's own
// mailbox. Past the mailbox's DailyLimit for the day it waits for the
// start of the next day on the workspace's clock.
func (s *Service) SendEmail(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, in Write) (Email, error) {
	var out Email
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = s.SendEmailTx(ctx, tx, user, m, personID, in)
		return err
	})
	if err != nil {
		return Email{}, wrapEmail("queueing an email", err)
	}
	return out, nil
}

// ReadyTx says whether a member's mailbox can send: ErrNotConfigured,
// ErrMailboxRequired or ErrNeedsReconnect when it cannot.
func (s *Service) ReadyTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	if s == nil || s.sealer == nil {
		return ErrNotConfigured
	}
	_, err := workingMailbox(ctx, tx, userID)
	return err
}

func workingMailbox(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (mailboxesdb.Mailbox, error) {
	mb, err := mailboxesdb.New(tx).GetMailbox(ctx, userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return mb, ErrMailboxRequired
	case err != nil:
		return mb, err
	case mb.NeedsReconnectSince != nil:
		return mb, ErrNeedsReconnect
	}
	return mb, nil
}

// SendEmailTx is SendEmail inside the caller's transaction: the email is
// queued if, and only if, tx commits.
func (s *Service) SendEmailTx(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, personID uuid.UUID, in Write) (Email, error) {
	if !m.Role.Can(tenants.PersonWrite) || !m.Role.Can(tenants.MailboxManageOwn) {
		return Email{}, ErrForbidden
	}
	if in.CaseID != uuid.Nil && !m.Role.Can(tenants.CaseWrite) {
		return Email{}, ErrForbidden
	}
	if s.sealer == nil {
		return Email{}, ErrNotConfigured
	}
	in, err := validWrite(in)
	if err != nil {
		return Email{}, err
	}
	addresses, err := contacts.EmailsOf(ctx, tx, personID)
	if err != nil {
		return Email{}, err
	}
	if len(addresses) == 0 {
		names, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return Email{}, err
		}
		if _, ok := names[personID]; !ok {
			return Email{}, ErrNotFound
		}
	}
	to, ok := theirs(addresses, in.To)
	agencyID := uuid.NullUUID{}
	if in.AgencyID != uuid.Nil {
		if in.CaseID == uuid.Nil {
			return Email{}, &InvalidError{Field: "case_id", Required: true, Message: "An email to an agency must be about a case."}
		}
		agency, err := cases.AgencyTx(ctx, tx, in.AgencyID)
		if errors.Is(err, cases.ErrNotFound) {
			return Email{}, &InvalidError{Field: "agency_id", Message: "agency_id must be an agency on the workspace's list."}
		}
		if err != nil {
			return Email{}, err
		}
		to, ok = agency.Email, true
		agencyID = uuid.NullUUID{UUID: agency.ID, Valid: true}
	}
	if !ok {
		return Email{}, &InvalidError{Field: "to", Message: "to must be one of the person's addresses."}
	}
	caseID := uuid.NullUUID{}
	if in.CaseID != uuid.Nil {
		owner, live, err := cases.PersonOf(ctx, tx, in.CaseID)
		if err != nil {
			return Email{}, err
		}
		if !live || owner != personID {
			return Email{}, &InvalidError{Field: "case_id", Message: "case_id must be a case of this person's."}
		}
		caseID = uuid.NullUUID{UUID: in.CaseID, Valid: true}
	}
	q := mailboxesdb.New(tx)
	mb, err := workingMailbox(ctx, tx, user.ID)
	if err != nil {
		return Email{}, err
	}
	status, sendAfter := StatusQueued, (*time.Time)(nil)
	now := s.now()
	day, err := tenants.TodayOf(ctx, tx, now)
	if err != nil {
		return Email{}, err
	}
	if mb.SentDay != nil && mb.SentDay.Equal(day) && mb.SentCount >= DailyLimit {
		next, err := nextDay(ctx, tx, now)
		if err != nil {
			return Email{}, err
		}
		status, sendAfter = StatusWaiting, &next
	}
	row, err := q.CreateEmail(ctx, mailboxesdb.CreateEmailParams{
		UserID: user.ID, PersonID: personID, CaseID: caseID, AgencyID: agencyID, ToAddress: to,
		Subject: in.Subject, Body: in.Text, Status: status, SendAfter: sendAfter,
	})
	if err != nil {
		return Email{}, err
	}
	var opts *river.InsertOpts
	if sendAfter != nil {
		opts = &river.InsertOpts{ScheduledAt: *sendAfter}
	}
	if _, err := s.inserter.InsertTx(ctx, tx, EmailArgs{TenantID: m.Tenant.ID, UserID: user.ID, EmailID: row.ID}, opts); err != nil {
		return Email{}, err
	}
	return emailFromRow(row), nil
}

// PendingEmails returns the caller's emails to a person from the last
// EmailsKept that have not gone (queued, waiting, sending or failed),
// newest first.
func (s *Service) PendingEmails(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID) ([]Email, error) {
	if !m.Role.Can(tenants.PersonRead) || !m.Role.Can(tenants.MailboxManageOwn) {
		return nil, ErrForbidden
	}
	var out []Email
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		names, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := names[personID]; !ok {
			return ErrNotFound
		}
		rows, err := mailboxesdb.New(tx).PendingEmails(ctx, mailboxesdb.PendingEmailsParams{
			PersonID: personID, UserID: user.ID, Since: s.now().Add(-EmailsKept), PageSize: pendingShown,
		})
		if err != nil {
			return err
		}
		out = make([]Email, len(rows))
		for i, r := range rows {
			out[i] = emailFromRow(r)
		}
		return nil
	})
	if err != nil {
		return nil, wrapEmail("reading emails", err)
	}
	return out, nil
}

// EmailWorker sends one email from its writer's mailbox, at most once.
type EmailWorker struct {
	river.WorkerDefaults[EmailArgs]
	Service *Service
}

// Timeout bounds one try: the SMTP client has its own per-step limits.
func (w *EmailWorker) Timeout(*river.Job[EmailArgs]) time.Duration { return 2 * time.Minute }

// Work sends the email. The status is set to sending before the message
// leaves, so a try that stops in the middle is not sent again: the next
// one finds it sending and marks it uncertain.
func (w *EmailWorker) Work(ctx context.Context, job *river.Job[EmailArgs]) error {
	return w.Service.sendEmail(ctx, job.Args, job.Attempt)
}

// prepared is what a send needs once its row is marked sending.
type prepared struct {
	email    mailboxesdb.MailboxEmail
	mailbox  mailboxesdb.Mailbox
	day      time.Time
	password string
}

func (s *Service) sendEmail(ctx context.Context, a EmailArgs, attempt int) error {
	if s.sealer == nil {
		return s.failEmail(ctx, a, FailureDisconnected)
	}
	var (
		p    prepared
		wait time.Time
		done bool
	)
	err := database.WithSystem(ctx, s.db, a.TenantID, func(tx pgx.Tx) error {
		q := mailboxesdb.New(tx)
		e, err := q.GetEmailForUpdate(ctx, a.EmailID)
		if errors.Is(err, pgx.ErrNoRows) {
			done = true // erased, or merged away and purged
			return nil
		}
		if err != nil {
			return err
		}
		fail := func(why string) error {
			done = true
			return q.MarkEmailFailed(ctx, mailboxesdb.MarkEmailFailedParams{ID: e.ID, Failure: &why})
		}
		switch e.Status {
		case StatusSent, StatusFailed:
			done = true
			return nil
		case StatusSending:
			return fail(FailureUncertain)
		}
		readOnly, err := tenants.ReadOnlyNow(ctx, tx, s.now())
		if err != nil {
			return err
		}
		if readOnly {
			return fail(FailureReadOnly)
		}
		addresses, err := contacts.EmailsOf(ctx, tx, e.PersonID)
		if err != nil {
			return err
		}
		if len(addresses) == 0 {
			names, err := contacts.Names(ctx, tx, []uuid.UUID{e.PersonID})
			if err != nil {
				return err
			}
			if _, ok := names[e.PersonID]; !ok {
				return fail(FailurePersonGone)
			}
		}
		if e.AgencyID.Valid {
			// To an agency: it must still be on the list, at that address.
			agency, err := cases.AgencyTx(ctx, tx, e.AgencyID.UUID)
			if errors.Is(err, cases.ErrNotFound) || (err == nil && agency.Email != e.ToAddress) {
				return fail(FailureAgencyGone)
			}
			if err != nil {
				return err
			}
		} else if _, ok := theirs(addresses, e.ToAddress); !ok {
			return fail(FailureAddressGone)
		}
		mb, err := q.GetMailbox(ctx, e.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(FailureDisconnected)
		}
		if err != nil {
			return err
		}
		if mb.NeedsReconnectSince != nil {
			return fail(FailureNeedsReconnect)
		}
		day, err := tenants.TodayOf(ctx, tx, s.now())
		if err != nil {
			return err
		}
		taken, err := q.TakeSend(ctx, mailboxesdb.TakeSendParams{ID: mb.ID, Day: day, DailyLimit: DailyLimit})
		if errors.Is(err, pgx.ErrNoRows) {
			// Working, so the day's limit is reached: wait for tomorrow.
			if wait, err = nextDay(ctx, tx, s.now()); err != nil {
				return err
			}
			return q.MarkEmailWaiting(ctx, mailboxesdb.MarkEmailWaitingParams{ID: e.ID, SendAfter: &wait})
		}
		if err != nil {
			return err
		}
		password, err := s.sealer.Open(taken.PasswordSealed, a.TenantID, taken.ID)
		if err != nil {
			return err
		}
		if err := q.MarkEmailSending(ctx, e.ID); err != nil {
			return err
		}
		p = prepared{email: e, mailbox: taken, day: day, password: password}
		return nil
	})
	if err != nil {
		return fmt.Errorf("mailboxes: preparing an email: %w", err)
	}
	if done {
		return nil
	}
	if !wait.IsZero() {
		return river.JobSnooze(time.Until(wait))
	}

	msg := messaging.Email{
		From: p.mailbox.Address, FromName: p.mailbox.DisplayName, To: p.email.ToAddress,
		Subject: p.email.Subject, Text: p.email.Body,
	}
	raw, err := msg.Bytes(s.now())
	if err != nil {
		s.giveBack(ctx, a.TenantID, p.mailbox.ID, p.day)
		return s.failEmail(ctx, a, FailureOther)
	}
	sendErr := s.dialer.Send(ctx, Server{Host: p.mailbox.Host, Port: int(p.mailbox.Port), Username: p.mailbox.Username, Password: p.password}, p.mailbox.Address, p.email.ToAddress, raw)
	if sendErr == nil {
		return s.recordSent(ctx, a, p)
	}
	s.giveBack(ctx, a.TenantID, p.mailbox.ID, p.day)
	var se *SendError
	if errors.As(sendErr, &se) {
		s.logger.InfoContext(ctx, "sending an email from a mailbox failed", "mailbox_id", p.mailbox.ID, "email_id", a.EmailID, "step", string(se.Step))
		switch se.Step {
		case StepSignIn:
			if err := s.needsReconnect(ctx, a.TenantID, a.UserID, p.mailbox.ID); err != nil {
				return err
			}
			return s.failEmail(ctx, a, FailureNeedsReconnect)
		case StepSender:
			return s.failEmail(ctx, a, FailureSender)
		case StepRecipient:
			return s.failEmail(ctx, a, FailureRecipient)
		}
	}
	if attempt >= emailTries {
		return s.failEmail(ctx, a, FailureOther)
	}
	if err := s.requeue(ctx, a); err != nil {
		return err
	}
	return fmt.Errorf("mailboxes: sending an email: %w", sendErr)
}

// recordSent marks the email sent and puts it on the person's timeline
// and the case's history, recorded in the audit log, in one transaction.
func (s *Service) recordSent(ctx context.Context, a EmailArgs, p prepared) error {
	bg := context.WithoutCancel(ctx)
	at := s.now().UTC()
	err := database.WithSystem(bg, s.db, a.TenantID, func(tx pgx.Tx) error {
		activityID, err := activities.RecordEmailTx(bg, tx, p.email.PersonID, p.email.UserID, p.email.Subject, p.email.Body, at)
		if err != nil {
			return err
		}
		if p.email.CaseID.Valid {
			if err := cases.RecordEmailSent(bg, tx, p.email.CaseID.UUID, p.email.UserID, activityID); err != nil {
				return err
			}
		}
		if err := mailboxesdb.New(tx).MarkEmailSent(bg, mailboxesdb.MarkEmailSentParams{
			ID: p.email.ID, SentAt: &at, ActivityID: uuid.NullUUID{UUID: activityID, Valid: true},
		}); err != nil {
			return err
		}
		meta := map[string]any{"mailbox_id": p.mailbox.ID, "email_id": p.email.ID, "activity_id": activityID}
		if p.email.CaseID.Valid {
			meta["case_id"] = p.email.CaseID.UUID
		}
		return audit.Record(bg, tx, audit.Event{
			TenantID: a.TenantID, ActorUserID: p.email.UserID, Action: "email.sent",
			EntityType: "person", EntityID: p.email.PersonID, Metadata: meta,
		})
	})
	if err != nil {
		// The message went: never send it again. The next try finds it
		// sending and marks it uncertain.
		return fmt.Errorf("mailboxes: recording a sent email: %w", err)
	}
	return nil
}

func (s *Service) failEmail(ctx context.Context, a EmailArgs, why string) error {
	bg := context.WithoutCancel(ctx)
	err := database.WithSystem(bg, s.db, a.TenantID, func(tx pgx.Tx) error {
		return mailboxesdb.New(tx).MarkEmailFailed(bg, mailboxesdb.MarkEmailFailedParams{ID: a.EmailID, Failure: &why})
	})
	if err != nil {
		return fmt.Errorf("mailboxes: marking an email failed: %w", err)
	}
	return nil
}

// requeue returns an email that did not leave to queued, to be tried
// again.
func (s *Service) requeue(ctx context.Context, a EmailArgs) error {
	bg := context.WithoutCancel(ctx)
	err := database.WithSystem(bg, s.db, a.TenantID, func(tx pgx.Tx) error {
		return mailboxesdb.New(tx).MarkEmailQueued(bg, a.EmailID)
	})
	if err != nil {
		return fmt.Errorf("mailboxes: returning an email to the queue: %w", err)
	}
	return nil
}

// MovePersonEmails moves one person's emails to another when the
// contacts module merges them (a contacts.MergeHook).
func MovePersonEmails(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	_, err := mailboxesdb.New(tx).MovePersonEmails(ctx, mailboxesdb.MovePersonEmailsParams{FromPerson: from, ToPerson: to})
	return err
}

// PurgeEmailsOf deletes for good every email to the people. Only the
// purge tool calls it, inside database.WithPurge.
func PurgeEmailsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return mailboxesdb.New(tx).PurgeEmailsOf(ctx, personIDs)
}

// PurgeFinishedEmails deletes emails that went or failed more than
// EmailsKept before now. Only the purge tool calls it.
func PurgeFinishedEmails(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return mailboxesdb.New(tx).PurgeFinishedEmails(ctx, ptr(now.Add(-EmailsKept)))
}

// nextDay is the start of the next day on the workspace's clock.
func nextDay(ctx context.Context, tx pgx.Tx, now time.Time) (time.Time, error) {
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return time.Time{}, err
	}
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc), nil
}

// theirs finds address among the person's, ignoring case, and returns it
// as the person's record has it.
func theirs(addresses []string, address string) (string, bool) {
	for _, a := range addresses {
		if strings.EqualFold(a, address) {
			return a, true
		}
	}
	return "", false
}

func validWrite(in Write) (Write, error) {
	in.To = strings.TrimSpace(in.To)
	in.Subject = strings.TrimSpace(in.Subject)
	in.Text = strings.ReplaceAll(in.Text, "\r\n", "\n")
	if in.To == "" {
		return in, &InvalidError{Field: "to", Required: true, Message: "to is required."}
	}
	if in.Subject == "" {
		return in, &InvalidError{Field: "subject", Required: true, Message: "subject is required."}
	}
	if utf8.RuneCountInString(in.Subject) > MaxSubject || strings.IndexFunc(in.Subject, unicode.IsControl) >= 0 {
		return in, &InvalidError{Field: "subject", Message: "subject must be one line of at most 200 characters."}
	}
	if strings.TrimSpace(in.Text) == "" {
		return in, &InvalidError{Field: "text", Required: true, Message: "text is required."}
	}
	if utf8.RuneCountInString(in.Text) > MaxText {
		return in, &InvalidError{Field: "text", Message: "text must be at most 10,000 characters."}
	}
	return in, nil
}

func emailFromRow(r mailboxesdb.MailboxEmail) Email {
	e := Email{
		ID: r.ID, PersonID: r.PersonID, To: r.ToAddress, Subject: r.Subject, Status: r.Status,
		Failure: r.Failure, SendAfter: r.SendAfter, SentAt: r.SentAt, CreatedAt: r.CreatedAt,
	}
	if r.CaseID.Valid {
		e.CaseID = &r.CaseID.UUID
	}
	return e
}

func wrapEmail(doing string, err error) error {
	var invalid *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrMailboxRequired) || errors.Is(err, ErrNeedsReconnect) || errors.As(err, &invalid) {
		return err
	}
	return fmt.Errorf("mailboxes: %s: %w", doing, err)
}
