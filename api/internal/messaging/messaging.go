// Package messaging is the messaging module: email to the people of a
// tenant (decision 0022). The team writes a mailing in English, French or
// both; an owner or admin sends it to a list, or to everyone, who can be
// emailed; the background worker sends it one person at a time through a
// Sender, with one-click unsubscribe. Bounces and complaints the mail
// provider reports stop further email to that address.
//
// It owns the tables mail_settings, mailings, mailing_recipients and
// email_suppressions. People are read through package contacts. Message
// text and addresses are personal data: never log them.
package messaging

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Errors from the service.
var (
	ErrNotFound      = errors.New("messaging: not found")
	ErrForbidden     = errors.New("messaging: not allowed")
	ErrInvalidCursor = errors.New("messaging: invalid cursor")
	// ErrMailOff means this deployment has no mail provider (MAIL_FROM).
	ErrMailOff = errors.New("messaging: email is not set up on this server")
	// ErrNoSettings means the tenant has not said who its email is from.
	ErrNoSettings = errors.New("messaging: the tenant's mail settings are not set")
	// ErrNotDraft means the mailing has been sent, or is being sent.
	ErrNotDraft = errors.New("messaging: the mailing is not a draft")
	// ErrNotScheduled means the mailing is not scheduled, so it cannot be
	// unscheduled.
	ErrNotScheduled = errors.New("messaging: the mailing is not scheduled")
	// ErrNotSending means the mailing is not being sent, so it cannot be
	// stopped.
	ErrNotSending = errors.New("messaging: the mailing is not being sent")
	// ErrNoRecipients means no one in the audience can be emailed.
	ErrNoRecipients = errors.New("messaging: no one in the audience can be emailed")
	// ErrNoAddress means the caller has no verified address for a test.
	ErrNoAddress = errors.New("messaging: the caller has no verified email address")
	// ErrCountTooSlow means counting a draft's audience took longer than
	// countTimeout and was stopped. Sending is not limited this way.
	ErrCountTooSlow = errors.New("messaging: counting the audience took too long")
)

// InvalidError reports input that failed validation. It never repeats the
// value.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "messaging: " + e.Message }

func invalid(field, message string) error { return &InvalidError{Field: field, Message: message} }

// Limits.
const (
	MaxNameRunes    = 200
	MaxSubjectRunes = 200
	MaxBodyRunes    = 50000
	DefaultPageSize = 25
	MaxPageSize     = 100
	// audienceBatch is how many people are read at a time when sending
	// or counting.
	audienceBatch = 500
	// countTimeout bounds counting a draft's audience, every query of it
	// together (decision 0031).
	countTimeout = 10 * time.Second
)

// Settings say who a tenant's email is from.
type Settings struct {
	FromName      string
	ReplyTo       string
	PostalAddress string
	UpdatedAt     time.Time
	// SendFrom is the address the tenant's own email goes from: its
	// verified sending domain's (decision 0091), or "" for Writ's. Only
	// filled where email is sent.
	SendFrom string
}

// Status is where a mailing is.
type Status string

// The statuses.
const (
	StatusDraft     Status = "draft"
	StatusScheduled Status = "scheduled"
	// StatusInReview is a trial workspace's first large mailing, waiting
	// for Writ's review (decision 0067).
	StatusInReview  Status = "in_review"
	StatusSending   Status = "sending"
	StatusSent      Status = "sent"
	StatusCancelled Status = "cancelled"
)

// Content is one language's version of a mailing.
type Content struct {
	Subject string
	Body    string
}

// Stats count what happened to a mailing's recipients.
type Stats struct {
	Waiting, Sent, Failed, Cancelled                              int
	Delivered, Bounced, Complained, Opened, Clicked, Unsubscribed int
}

// Mailing is one mailing.
type Mailing struct {
	ID     uuid.UUID
	Name   string
	Status Status
	// EN and FR are nil for a language not written.
	EN, FR *Content
	// ListID is uuid.Nil for everyone.
	ListID       uuid.UUID
	RequireOptIn bool
	// Picture is nil for none; PictureAlt describes it in each language
	// ("en", "fr"), and stays when it is taken away.
	Picture        *Picture
	PictureAlt     map[string]string
	RecipientCount *int
	// Stats is nil for a draft.
	Stats *Stats
	// Test is its subject test, or nil (decision 0061). Once sent,
	// TestEndsAt says when its wait ends, VariantStats count each group
	// ("a", "b"), and Winner is the subject the rest got, once chosen.
	Test         *SubjectTest
	TestEndsAt   *time.Time
	VariantStats map[string]*Stats
	Winner       *Winner

	CreatedBy  uuid.UUID
	SentBy     uuid.UUID
	StartedAt  *time.Time
	FinishedAt *time.Time
	// ScheduledAt and ScheduledBy say when it is to be sent and by whom,
	// while scheduled, and stay once sent (decision 0058).
	ScheduledAt *time.Time
	ScheduledBy uuid.UUID
	// ScheduleFailure says why a scheduled mailing returned to draft.
	ScheduleFailure ScheduleFailure
	// ReviewRequestedAt is when it began waiting for Writ's review, while
	// in review (decision 0067); kept once approved.
	ReviewRequestedAt *time.Time
	// ReviewRefusal is Writ's note when it refused the mailing at review,
	// until it is changed or sent.
	ReviewRefusal string
	// HeldUntil is when sending carries on, while the trial's daily limit
	// holds it.
	HeldUntil *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Draft is a new mailing. With TemplateID, its text is copied from that
// template, and EN and FR must be nil.
type Draft struct {
	Name         string
	EN, FR       *Content
	ListID       uuid.UUID
	RequireOptIn bool
	TemplateID   uuid.UUID
	// Test is a subject test, or nil.
	Test *SubjectTest
}

// Patch changes a draft. Nil fields are left alone; the Clear fields
// empty the optional ones.
type Patch struct {
	Name         *string
	EN, FR       *Content
	ListID       *uuid.UUID
	RequireOptIn *bool
	// PictureAltEN and PictureAltFR describe the picture.
	PictureAltEN, PictureAltFR *string
	ClearEN                    bool
	ClearFR                    bool
	ClearList                  bool
	// Test replaces the subject test; ClearTest takes it away.
	Test      *SubjectTest
	ClearTest bool
}

// DB is what the service needs from the database.
type DB interface {
	database.Beginner
}

// Service implements the messaging module's API side.
type Service struct {
	db       DB
	inserter jobs.Inserter
	mailOn   bool
	events   events.Publisher
	files    files.Store
	// clicks says whether the worker counts clicks (MAIL_TRACK_CLICKS),
	// so the mail settings can say whether a subject test's winner is
	// chosen by clicks (decision 0061). Only reported; nothing here
	// decides by it.
	clicks bool
	// reserved are Writ's own domains, which no workspace may send from
	// (decision 0091).
	reserved []string
	// domainsOn says whether workspaces may add sending domains
	// (SENDING_DOMAINS): the worker must be allowed to make SES
	// identities.
	domainsOn bool
}

// WithClicks records whether this deployment counts clicks on links
// (MAIL_TRACK_CLICKS, decision 0044).
func (s *Service) WithClicks(on bool) *Service {
	s.clicks = on
	return s
}

// ClicksCounted says whether this deployment counts clicks on links.
func (s *Service) ClicksCounted() bool { return s.clicks }

// NewService returns a Service. db is the application pool; inserter
// enqueues the sending jobs. mailOn says whether this deployment can send
// email at all (MAIL_FROM is set); without it, drafts can be written but
// nothing sent.
func NewService(db DB, inserter jobs.Inserter, mailOn bool) *Service {
	return &Service{db: db, inserter: inserter, mailOn: mailOn}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// GetSettings returns the tenant's mail settings, or nil if they are not
// set.
func (s *Service) GetSettings(ctx context.Context, user auth.User, m tenants.Membership) (*Settings, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return nil, err
	}
	var out *Settings
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetMailSettings(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = ptr(toSettings(row))
		return nil
	})
	return out, wrap("reading mail settings", err)
}

// PutSettings sets the tenant's mail settings.
func (s *Service) PutSettings(ctx context.Context, user auth.User, m tenants.Membership, in Settings) (Settings, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return Settings{}, err
	}
	in.FromName = strings.TrimSpace(in.FromName)
	in.ReplyTo = strings.TrimSpace(in.ReplyTo)
	in.PostalAddress = strings.Join(lines(in.PostalAddress), "\n")
	switch {
	case in.FromName == "" || utf8.RuneCountInString(in.FromName) > 100 || hasControl(in.FromName):
		return Settings{}, invalid("from_name", "from_name must be 1 to 100 characters on one line.")
	case !validAddress(in.ReplyTo):
		return Settings{}, invalid("reply_to", "reply_to must be an email address.")
	case in.PostalAddress == "" || utf8.RuneCountInString(in.PostalAddress) > 300:
		return Settings{}, invalid("postal_address", "postal_address must be 1 to 300 characters.")
	}
	var out Settings
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).PutMailSettings(ctx, messagingdb.PutMailSettingsParams{
			FromName: in.FromName, ReplyTo: in.ReplyTo, PostalAddress: in.PostalAddress, UpdatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		out = toSettings(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "mail_settings.updated",
			EntityType: "tenant", EntityID: m.Tenant.ID,
		})
	})
	return out, wrap("setting mail settings", err)
}

// Create writes a new draft.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, d Draft) (Mailing, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Mailing{}, err
	}
	d.Name = strings.TrimSpace(d.Name)
	if d.TemplateID != uuid.Nil && (d.EN != nil || d.FR != nil) {
		return Mailing{}, invalid("template_id", "Send template_id, or en and fr, not both.")
	}
	if err := validDraft(d.Name, d.EN, d.FR); err != nil {
		return Mailing{}, err
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := liveList(ctx, tx, d.ListID); err != nil {
			return err
		}
		if d.TemplateID != uuid.Nil {
			var err error
			if d.EN, d.FR, err = templateText(ctx, tx, d.TemplateID); err != nil {
				return err
			}
		}
		if err := validTest(d.Test, d.EN, d.FR); err != nil {
			return err
		}
		enS, enB := contentArgs(d.EN)
		frS, frB := contentArgs(d.FR)
		testEN, testFR, share, wait := testArgs(d.Test)
		row, err := messagingdb.New(tx).CreateMailing(ctx, messagingdb.CreateMailingParams{
			Name: d.Name, SubjectEn: enS, BodyEn: enB, SubjectFr: frS, BodyFr: frB,
			ListID: nullUUID(d.ListID), RequireOptIn: d.RequireOptIn, CreatedBy: user.ID,
			TestSubjectEn: testEN, TestSubjectFr: testFR, TestShare: share, TestWaitHours: wait,
		})
		if err != nil {
			return err
		}
		out = toMailing(row, nil)
		return nil
	})
	return out, wrap("creating a mailing", err)
}

// Get returns one mailing.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Mailing, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Mailing{}, err
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetMailing(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		withStats, err := attachStats(ctx, tx, []messagingdb.Mailing{row})
		out = withStats[0]
		return err
	})
	return out, wrap("reading a mailing", err)
}

// List returns one page of mailings, newest first, and the cursor for the
// next page, "" on the last.
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Mailing, string, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var out []Mailing
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := messagingdb.New(tx).ListMailings(ctx, messagingdb.ListMailingsParams{
			After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		out, err = attachStats(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing mailings", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}

// HasSentMailing says whether the tenant has sent, or is sending, a
// mailing, for Today's checklist (decision 0053).
func (s *Service) HasSentMailing(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return false, err
	}
	var sent bool
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		sent, err = messagingdb.New(tx).HasSentMailing(ctx)
		return err
	})
	return sent, wrap("checking for a sent mailing", err)
}

// Update changes a draft.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p Patch) (Mailing, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Mailing{}, err
	}
	if (p.EN != nil && p.ClearEN) || (p.FR != nil && p.ClearFR) || (p.ListID != nil && p.ClearList) || (p.Test != nil && p.ClearTest) {
		return Mailing{}, invalid("clear", "clear names a field that is also being set.")
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		status := Status(row.Status)
		if status != StatusDraft && status != StatusScheduled {
			return ErrNotDraft
		}
		cur := toMailing(row, nil)
		name, en, fr, list, optIn, test := cur.Name, cur.EN, cur.FR, cur.ListID, cur.RequireOptIn, cur.Test
		if p.Name != nil {
			name = strings.TrimSpace(*p.Name)
		}
		switch {
		case p.EN != nil:
			en = p.EN
		case p.ClearEN:
			en = nil
		}
		switch {
		case p.FR != nil:
			fr = p.FR
		case p.ClearFR:
			fr = nil
		}
		switch {
		case p.ListID != nil:
			list = *p.ListID
			if err := liveList(ctx, tx, list); err != nil {
				return err
			}
		case p.ClearList:
			list = uuid.Nil
		}
		if p.RequireOptIn != nil {
			optIn = *p.RequireOptIn
		}
		switch {
		case p.Test != nil:
			test = p.Test
		case p.ClearTest:
			test = nil
		case test != nil:
			// Removing a language removes subject B in it, and a test
			// left with no subject goes (decision 0061). Adding one needs
			// subject B in it, sent with it.
			kept := *test
			if en == nil {
				kept.SubjectEN = nil
			}
			if fr == nil {
				kept.SubjectFR = nil
			}
			test = &kept
			if kept.SubjectEN == nil && kept.SubjectFR == nil {
				test = nil
			}
		}
		altEN, altFR := cur.PictureAlt["en"], cur.PictureAlt["fr"]
		for _, a := range []struct {
			field string
			in    *string
			out   *string
		}{{"picture_alt.en", p.PictureAltEN, &altEN}, {"picture_alt.fr", p.PictureAltFR, &altFR}} {
			if a.in == nil {
				continue
			}
			v := strings.TrimSpace(*a.in)
			if utf8.RuneCountInString(v) > MaxAltLength || hasControl(v) {
				return invalid(a.field, a.field+" must be one line of at most 300 characters.")
			}
			*a.out = v
		}
		if err := validDraft(name, en, fr); err != nil {
			return err
		}
		if err := validTest(test, en, fr); err != nil {
			return err
		}
		enS, enB := contentArgs(en)
		frS, frB := contentArgs(fr)
		testEN, testFR, share, wait := testArgs(test)
		row, err = q.UpdateDraft(ctx, messagingdb.UpdateDraftParams{
			ID: id, Name: name, SubjectEn: enS, BodyEn: enB, SubjectFr: frS, BodyFr: frB,
			ListID: nullUUID(list), RequireOptIn: optIn, PictureAltEn: altEN, PictureAltFr: altFR,
			TestSubjectEn: testEN, TestSubjectFr: testFR, TestShare: share, TestWaitHours: wait,
		})
		if err != nil {
			return err
		}
		// A scheduled mailing that changes is not sent until someone who
		// may send it schedules it again.
		if status == StatusScheduled {
			if err := recordUnscheduled(ctx, tx, m.Tenant.ID, user.ID, id, "changed"); err != nil {
				return err
			}
		}
		out = toMailing(row, nil)
		return nil
	})
	return out, wrap("changing a mailing", err)
}

// Delete deletes a draft. A mailing that was sent stays, as a record.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return err
	}
	var picture string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		status := Status(row.Status)
		if status != StatusDraft && status != StatusScheduled {
			return ErrNotDraft
		}
		if row.PictureKey != nil {
			picture = *row.PictureKey
		}
		if _, err = q.DeleteDraft(ctx, id); err != nil {
			return err
		}
		if status == StatusScheduled {
			return recordUnscheduled(ctx, tx, m.Tenant.ID, user.ID, id, "deleted")
		}
		return nil
	})
	if err == nil {
		// The database has forgotten it; now the file goes.
		s.forget(ctx, picture)
	}
	return wrap("deleting a mailing", err)
}

// Send sends a draft to its audience: everyone on its list (or in the
// tenant) with an email address, who has not opted out of email (and has
// opted in, if the mailing requires it), whose address has not bounced or
// complained. The audience is fixed now; the worker sends in the
// background.
func (s *Service) Send(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Mailing, error) {
	if err := allowed(m, tenants.MailingSend); err != nil {
		return Mailing{}, err
	}
	if !s.mailOn {
		return Mailing{}, ErrMailOff
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if status := Status(row.Status); status != StatusDraft && status != StatusScheduled {
			return ErrNotDraft
		}
		if row, err = startSending(ctx, tx, s.inserter, m.Tenant.ID, user.ID, row, false); err != nil {
			return err
		}
		withStats, err := attachStats(ctx, tx, []messagingdb.Mailing{row})
		out = withStats[0]
		return err
	})
	return out, wrap("sending a mailing", err)
}

// startSending checks a draft or scheduled mailing can go now, fixes its
// audience, marks it sending as userID, records it in the audit log and
// enqueues the job that sends it. Sending at once and sending on
// schedule both use it.
func startSending(ctx context.Context, tx pgx.Tx, inserter jobs.Inserter, tenantID, userID uuid.UUID, row messagingdb.Mailing, scheduled bool) (messagingdb.Mailing, error) {
	q := messagingdb.New(tx)
	settings, err := q.GetMailSettings(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return row, ErrNoSettings
		}
		return row, err
	}
	mailing := toMailing(row, nil)
	if mailing.EN == nil && mailing.FR == nil {
		return row, invalid("en", "Write the mailing in English, French or both before sending it.")
	}
	if err := liveList(ctx, tx, mailing.ListID); err != nil {
		return row, err
	}
	// The audience is written in a savepoint, so that a scheduled
	// mailing refused for it, whose job keeps its transaction to record
	// why, leaves no recipients behind.
	audience, err := tx.Begin(ctx)
	if err != nil {
		return row, err
	}
	defer func() { _ = audience.Rollback(ctx) }()
	count, err := addAudience(ctx, audience, tenantID, mailing)
	if err != nil {
		return row, err
	}
	if count == 0 {
		return row, ErrNoRecipients
	}
	if mailing.Test != nil && count < MinTestAudience {
		return row, ErrAudienceTooSmall
	}
	review, err := needsReview(ctx, tx, settings, count)
	if err != nil {
		return row, err
	}
	if review {
		// The audience is fixed again when it is approved: the savepoint
		// is rolled back first, leaving no recipients, so that the hold
		// is not inside it.
		if err := audience.Rollback(ctx); err != nil {
			return row, err
		}
		return holdForReview(ctx, tx, tenantID, userID, row, count)
	}
	if err := audience.Commit(ctx); err != nil {
		return row, err
	}
	status, send := StatusSending, SendArgs{TenantID: tenantID, MailingID: mailing.ID, UserID: userID}
	var testEnds *time.Time
	if mailing.Test != nil {
		ends, err := startTest(ctx, tx, mailing, count)
		if err != nil {
			return row, err
		}
		status, send.Test, testEnds = StatusTesting, true, &ends
	}
	row, err = q.StartSending(ctx, messagingdb.StartSendingParams{
		ID: mailing.ID, Status: string(status), SentBy: nullUUID(userID), TestEndsAt: testEnds,
		RecipientCount: pgtype.Int4{Int32: int32(count), Valid: true}, //nolint:gosec // bounded by the tenant's people
	})
	if err != nil {
		return row, err
	}
	metadata := map[string]any{"recipients": count, "require_opt_in": mailing.RequireOptIn}
	if t := mailing.Test; t != nil {
		metadata["subject_test"] = map[string]any{
			"share": t.Share, "wait_hours": t.WaitHours, "group": testGroupSize(count, t.Share),
		}
	}
	if mailing.ListID != uuid.Nil {
		metadata["list_id"] = mailing.ListID
	}
	if scheduled {
		metadata["scheduled"] = true
	}
	if err := audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: userID, Action: "mailing.sent", EntityType: "mailing",
		EntityID: mailing.ID, Metadata: metadata,
	}); err != nil {
		return row, err
	}
	if _, err := inserter.InsertTx(ctx, tx, send, nil); err != nil {
		return row, fmt.Errorf("enqueueing the mailing: %w", err)
	}
	if testEnds != nil {
		decide := TestDecideArgs{TenantID: tenantID, MailingID: mailing.ID, UserID: userID}
		if _, err := inserter.InsertTx(ctx, tx, decide, &river.InsertOpts{ScheduledAt: *testEnds}); err != nil {
			return row, fmt.Errorf("enqueueing the end of the subject test: %w", err)
		}
	}
	return row, nil
}

// addAudience copies the mailing's audience into its recipients and says
// how many there are.
func addAudience(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, mailing Mailing) (int, error) {
	q := messagingdb.New(tx)
	total := 0
	err := eachRecipient(ctx, tx, tenantID, mailing, func(batch recipients) error {
		n, err := q.AddRecipients(ctx, messagingdb.AddRecipientsParams{
			MailingID: mailing.ID, PersonIds: batch.ids, Emails: batch.emails, Languages: batch.languages,
		})
		total += int(n)
		return err
	})
	return total, err
}

// recipients is one batch of a mailing's audience: who, at which address,
// and in which language ("en", "fr" or "both").
type recipients struct {
	ids       []uuid.UUID
	emails    []string
	languages []string
}

// eachRecipient walks the mailing's audience now, a batch at a time: the
// people on its list (or everyone) with an email address, not opted out
// of email (and opted in, when it requires it), whose address is not
// suppressed. Sending and counting both use it, so they cannot disagree.
func eachRecipient(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, mailing Mailing, fn func(recipients) error) error {
	q := messagingdb.New(tx)
	err := contacts.EachEmailable(ctx, tx, mailing.ListID, audienceBatch, func(people []contacts.Emailable) error {
		var ids []uuid.UUID
		var emails, languages []string
		var hashes [][]byte
		for _, p := range people {
			if !reachable(p, mailing.RequireOptIn) {
				continue
			}
			ids = append(ids, p.ID)
			emails = append(emails, p.Email)
			languages = append(languages, recipientLanguage(p.Language, mailing.EN != nil, mailing.FR != nil))
			hashes = append(hashes, addressHash(tenantID, p.Email))
		}
		if len(ids) == 0 {
			return nil
		}
		suppressed, err := q.SuppressedAmong(ctx, hashes)
		if err != nil {
			return err
		}
		skip := make(map[string]bool, len(suppressed))
		for _, h := range suppressed {
			skip[string(h)] = true
		}
		var keep recipients
		for i := range ids {
			if !skip[string(hashes[i])] {
				keep.ids = append(keep.ids, ids[i])
				keep.emails = append(keep.emails, emails[i])
				keep.languages = append(keep.languages, languages[i])
			}
		}
		if len(keep.ids) == 0 {
			return nil
		}
		return fn(keep)
	})
	if errors.Is(err, contacts.ErrNotFound) {
		return invalid("list_id", "The mailing's list has been deleted; choose another.")
	}
	return err
}

// reachable says whether a mailing may go to a person, before the
// tenant's suppressed addresses are checked: they have an address, have
// not opted out of email, and have opted in when the mailing requires it.
func reachable(p contacts.Emailable, requireOptIn bool) bool {
	if p.Email == "" {
		return false
	}
	switch p.Consent {
	case contacts.OptedOut:
		return false
	case contacts.OptedIn:
		return true
	default:
		return !requireOptIn
	}
}

// Audience is how many people a draft would go to now, and in which
// language.
type Audience struct {
	Count, EN, FR, Both int
	// TestGroup is how many would be in each group of its subject test,
	// or nil without one.
	TestGroup *int
}

// Audience counts the people a draft would be sent to now, by the rules
// sending uses. Before either version is written, languages are counted
// as if both were. A mailing that is no longer a draft is ErrNotDraft.
// The whole count has countTimeout; past it, ErrCountTooSlow. It walks
// the audience exactly as Send does (eachRecipient), so the two agree.
func (s *Service) Audience(caller context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Audience, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Audience{}, err
	}
	var out Audience
	ctx, cancel := context.WithTimeout(caller, countTimeout)
	defer cancel()
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetMailing(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !unsent(Status(row.Status)) {
			return ErrNotDraft
		}
		mailing := toMailing(row, nil)
		if mailing.EN == nil && mailing.FR == nil {
			// Placeholders: only whether a version exists matters here.
			mailing.EN, mailing.FR = &Content{}, &Content{}
		}
		defer func() {
			if mailing.Test != nil {
				out.TestGroup = ptr(testGroupSize(out.Count, mailing.Test.Share))
			}
		}()
		return eachRecipient(ctx, tx, m.Tenant.ID, mailing, func(batch recipients) error {
			for _, lang := range batch.languages {
				out.Count++
				switch lang {
				case "en":
					out.EN++
				case "fr":
					out.FR++
				default:
					out.Both++
				}
			}
			return nil
		})
	})
	return out, wrap("counting a mailing's audience", tooSlow(caller, err))
}

// tooSlow is ErrCountTooSlow when err comes from the count's own deadline
// running out, not from the caller giving up; otherwise err.
func tooSlow(caller context.Context, err error) error {
	if err != nil && errors.Is(err, context.DeadlineExceeded) && caller.Err() == nil {
		return ErrCountTooSlow
	}
	return err
}

// recipientLanguage is the version a person gets: their own if it was
// written, both when their language is not known and both were written,
// or else whichever was written.
func recipientLanguage(lang contacts.Language, hasEN, hasFR bool) string {
	switch {
	case lang == contacts.LanguageFrench && hasFR, !hasEN:
		return "fr"
	case lang == contacts.LanguageEnglish && hasEN, !hasFR:
		return "en"
	default:
		return "both"
	}
}

// Cancel stops a mailing being sent. Whoever has not been sent it yet
// will not be.
func (s *Service) Cancel(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Mailing, error) {
	if err := allowed(m, tenants.MailingSend); err != nil {
		return Mailing{}, err
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if status := Status(row.Status); status != StatusSending && status != StatusTesting {
			return ErrNotSending
		}
		n, err := q.CancelQueued(ctx, id)
		if err != nil {
			return err
		}
		if row, err = q.CancelSending(ctx, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "mailing.cancelled", EntityType: "mailing",
			EntityID: id, Metadata: map[string]any{"not_sent": n},
		}); err != nil {
			return err
		}
		withStats, err := attachStats(ctx, tx, []messagingdb.Mailing{row})
		out = withStats[0]
		return err
	})
	return out, wrap("cancelling a mailing", err)
}

// SendTest sends the mailing, in every language it is written in, to the
// caller's own verified address, marked as a test. Its unsubscribe link
// does nothing.
func (s *Service) SendTest(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return err
	}
	if !s.mailOn {
		return ErrMailOff
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailing(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if user.Email == nil {
			return ErrNoAddress
		}
		if row.SubjectEn == nil && row.SubjectFr == nil {
			return invalid("en", "Write the mailing in English, French or both before testing it.")
		}
		if _, err := q.GetMailSettings(ctx); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoSettings
			}
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, TestArgs{TenantID: m.Tenant.ID, MailingID: id, UserID: user.ID}, nil)
		return err
	})
	return wrap("testing a mailing", err)
}

func validDraft(name string, en, fr *Content) error {
	if name == "" || utf8.RuneCountInString(name) > MaxNameRunes {
		return invalid("name", "name must be 1 to 200 characters.")
	}
	for field, c := range map[string]*Content{"en": en, "fr": fr} {
		if c == nil {
			continue
		}
		c.Subject = strings.TrimSpace(c.Subject)
		c.Body = strings.TrimSpace(normalise(c.Body))
		if c.Subject == "" || utf8.RuneCountInString(c.Subject) > MaxSubjectRunes || hasControl(c.Subject) {
			return invalid(field+".subject", field+".subject must be 1 to 200 characters on one line.")
		}
		if c.Body == "" || utf8.RuneCountInString(c.Body) > MaxBodyRunes {
			return invalid(field+".body", field+".body must be 1 to 50000 characters.")
		}
	}
	return nil
}

func liveList(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	live, err := contacts.LiveList(ctx, tx, id)
	if err != nil {
		return err
	}
	if !live {
		return invalid("list_id", "list_id is not one of this tenant's lists.")
	}
	return nil
}

func validAddress(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// addressHash is how an address is kept in email_suppressions: a hash of
// the tenant and the address in lower case.
func addressHash(tenantID uuid.UUID, address string) []byte {
	sum := sha256.Sum256([]byte(tenantID.String() + "\x00" + strings.ToLower(strings.TrimSpace(address))))
	return sum[:]
}

// unsent says whether a mailing has no recipients yet: a draft, or
// scheduled.
func unsent(s Status) bool { return s == StatusDraft || s == StatusScheduled }

func attachStats(ctx context.Context, tx pgx.Tx, rows []messagingdb.Mailing) ([]Mailing, error) {
	var ids []uuid.UUID
	for _, row := range rows {
		if !unsent(Status(row.Status)) {
			ids = append(ids, row.ID)
		}
	}
	stats := map[uuid.UUID]*Stats{}
	if len(ids) > 0 {
		counted, err := messagingdb.New(tx).MailingStats(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, c := range counted {
			stats[c.MailingID] = &Stats{
				Waiting: int(c.Waiting), Sent: int(c.Sent), Failed: int(c.Failed), Cancelled: int(c.Cancelled),
				Delivered: int(c.Delivered), Bounced: int(c.Bounced), Complained: int(c.Complained),
				Opened: int(c.Opened), Clicked: int(c.Clicked), Unsubscribed: int(c.Unsubscribed),
			}
		}
	}
	var tested []uuid.UUID
	for _, row := range rows {
		if row.TestEndsAt != nil {
			tested = append(tested, row.ID)
		}
	}
	variants := map[uuid.UUID]map[string]*Stats{}
	if len(tested) > 0 {
		counted, err := messagingdb.New(tx).VariantStats(ctx, tested)
		if err != nil {
			return nil, err
		}
		for _, c := range counted {
			if variants[c.MailingID] == nil {
				variants[c.MailingID] = map[string]*Stats{}
			}
			variants[c.MailingID][c.Variant] = &Stats{
				Waiting: int(c.Waiting), Sent: int(c.Sent), Failed: int(c.Failed), Cancelled: int(c.Cancelled),
				Delivered: int(c.Delivered), Bounced: int(c.Bounced), Complained: int(c.Complained),
				Opened: int(c.Opened), Clicked: int(c.Clicked), Unsubscribed: int(c.Unsubscribed),
			}
		}
	}
	out := make([]Mailing, len(rows))
	for i, row := range rows {
		st := stats[row.ID]
		if st == nil && !unsent(Status(row.Status)) {
			st = &Stats{}
		}
		out[i] = toMailing(row, st)
		if row.TestEndsAt != nil {
			v := variants[row.ID]
			for _, k := range []string{VariantA, VariantB} {
				if v == nil {
					v = map[string]*Stats{}
				}
				if v[k] == nil {
					v[k] = &Stats{}
				}
			}
			out[i].VariantStats = v
		}
	}
	return out, nil
}

func toSettings(row messagingdb.MailSetting) Settings {
	return Settings{FromName: row.FromName, ReplyTo: row.ReplyTo, PostalAddress: row.PostalAddress, UpdatedAt: row.UpdatedAt}
}

func toMailing(row messagingdb.Mailing, stats *Stats) Mailing {
	out := Mailing{
		ID: row.ID, Name: row.Name, Status: Status(row.Status), ListID: row.ListID.UUID,
		PictureAlt:   map[string]string{"en": row.PictureAltEn, "fr": row.PictureAltFr},
		RequireOptIn: row.RequireOptIn, Stats: stats, CreatedBy: row.CreatedBy, SentBy: row.SentBy.UUID,
		StartedAt: row.StartedAt, FinishedAt: row.FinishedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		ScheduledAt: row.ScheduledAt, ScheduledBy: row.ScheduledBy.UUID,
		Test: toSubjectTest(row), TestEndsAt: row.TestEndsAt, Winner: toWinner(row),
	}
	if row.ScheduleFailure != nil {
		out.ScheduleFailure = ScheduleFailure(*row.ScheduleFailure)
	}
	out.ReviewRequestedAt, out.HeldUntil = row.ReviewRequestedAt, row.HeldUntil
	if row.ReviewRefusal != nil {
		out.ReviewRefusal = *row.ReviewRefusal
	}
	if row.SubjectEn != nil && row.BodyEn != nil {
		out.EN = &Content{Subject: *row.SubjectEn, Body: *row.BodyEn}
	}
	if row.SubjectFr != nil && row.BodyFr != nil {
		out.FR = &Content{Subject: *row.SubjectFr, Body: *row.BodyFr}
	}
	if row.RecipientCount.Valid {
		out.RecipientCount = ptr(int(row.RecipientCount.Int32))
	}
	if row.PictureID.Valid && row.PictureKey != nil {
		out.Picture = &Picture{
			ID: row.PictureID.UUID, Width: int(row.PictureWidth.Int32), Height: int(row.PictureHeight.Int32), Key: *row.PictureKey,
		}
	}
	return out
}

func contentArgs(c *Content) (*string, *string) {
	if c == nil {
		return nil, nil
	}
	return &c.Subject, &c.Body
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func ptr[T any](v T) *T { return &v }

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// wrap adds context to unexpected errors and passes the module's own
// through unchanged.
func wrap(what string, err error) error {
	var invalidErr *InvalidError
	switch {
	case err == nil,
		errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrMailOff), errors.Is(err, ErrNoSettings), errors.Is(err, ErrNotDraft),
		errors.Is(err, ErrNotSending), errors.Is(err, ErrNoRecipients), errors.Is(err, ErrNoAddress),
		errors.Is(err, ErrCountTooSlow), errors.Is(err, ErrNoFiles), errors.Is(err, ErrNotScheduled), errors.Is(err, ErrTooManyTemplates), errors.As(err, &invalidErr),
		errors.Is(err, ErrAudienceTooSmall), errors.Is(err, ErrNotTesting), errors.Is(err, ErrTestBusy):
		return err
	}
	return fmt.Errorf("messaging: %s: %w", what, err)
}

// MailingTx returns one mailing, without its counts, inside the caller's
// tenant transaction: for other modules' background work, such as the
// compliance check (decision 0095), which has no Membership. ErrNotFound
// for none.
func MailingTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Mailing, error) {
	row, err := messagingdb.New(tx).GetMailing(ctx, id)
	if err != nil {
		return Mailing{}, notFoundIfNoRows(err)
	}
	return toMailing(row, nil), nil
}

// Editable says whether a mailing's text can still change: a draft, or
// one scheduled (changing it returns it to draft).
func (m Mailing) Editable() bool {
	return m.Status == StatusDraft || m.Status == StatusScheduled
}
