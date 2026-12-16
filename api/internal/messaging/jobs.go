package messaging

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// fromFor is the address a tenant's own email goes from: its verified
// sending domain's, or the platform's.
func (m Mailer) fromFor(s Settings) string {
	if s.SendFrom != "" {
		return s.SendFrom
	}
	return m.From
}

// Mailer is what the worker needs to send email.
type Mailer struct {
	Sender Sender
	// From is the platform's sending address (MAIL_FROM). Each tenant
	// sends as itself by name, from this address, with replies to its
	// own.
	From string
	// APIURL and WebURL are this deployment's public addresses
	// (PUBLIC_API_URL, WEB_URL), with no trailing slash, for the
	// unsubscribe links.
	APIURL string
	WebURL string
	// TrackClicks lets the provider count clicks on the links in a
	// mailing's text (MAIL_TRACK_CLICKS, decision 0044). Off, every link
	// is marked not to be tracked.
	TrackClicks bool
}

// NewMailer checks a worker's mail settings and returns its Mailer. from
// is the sending address; sender is the mail provider (Amazon SES, or the
// file stand-in in development); apiURL and webURL are absolute http or
// https addresses.
func NewMailer(from string, sender Sender, apiURL, webURL string) (Mailer, error) {
	var errs []error
	if !validAddress(from) {
		errs = append(errs, errors.New("MAIL_FROM: is not a bare email address"))
	}
	if sender == nil {
		errs = append(errs, errors.New("MAIL_FROM: needs a mail provider"))
	}
	for name, v := range map[string]string{"PUBLIC_API_URL": apiURL, "WEB_URL": webURL} {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			errs = append(errs, fmt.Errorf("%s: is not an http or https address", name))
		}
	}
	if len(errs) > 0 {
		return Mailer{}, errors.Join(errs...)
	}
	return Mailer{
		Sender: sender, From: from,
		APIURL: strings.TrimRight(apiURL, "/"), WebURL: strings.TrimRight(webURL, "/"),
	}, nil
}

// errNoMailer is returned by the jobs on a worker with no mail provider.
// They are tried again, so a mailing waits for one to be set up.
var errNoMailer = errors.New("messaging: this worker has no mail provider (MAIL_FROM)")

// sendBatch is how many recipients are taken at a time.
const sendBatch = 50

// SendArgs is the job that sends a mailing. It names the tenant, the
// mailing and the person who sent it, and nothing else.
type SendArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MailingID uuid.UUID `json:"mailing_id"`
	UserID    uuid.UUID `json:"user_id"`
	// Test sends only a subject test's groups, while the mailing is
	// testing, and leaves the rest and finishing to the job enqueued when
	// the winner is chosen (decision 0061).
	Test bool `json:"test,omitempty"`
}

// Kind is the job's name.
func (SendArgs) Kind() string { return "mailing.send" }

// InsertOpts allows many attempts: a mail provider that is down for a
// while delays the mailing rather than ending it. Each attempt carries on
// where the last stopped.
func (SendArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 25} }

// SendWorker sends a mailing to its recipients, a batch at a time, as the
// person who sent it.
type SendWorker struct {
	river.WorkerDefaults[SendArgs]
	DB     DB
	Mailer Mailer
	// Files holds mailings' pictures (decision 0052). A mailing with a
	// picture is not sent by a worker without it.
	Files files.Store
	// Now is the clock for the trial's daily limit; nil is time.Now.
	Now func() time.Time
}

func (w *SendWorker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Timeout allows for a large mailing; a mailing not finished in time
// continues on the next attempt.
func (w *SendWorker) Timeout(*river.Job[SendArgs]) time.Duration { return 30 * time.Minute }

// Work sends until no one is left to send to, then marks the mailing
// sent. Each recipient is sent at most once: one taken but not known to
// have been sent when a worker stops is marked failed, not sent again.
func (w *SendWorker) Work(ctx context.Context, job *river.Job[SendArgs]) error {
	err := w.work(ctx, job.Args)
	if err != nil && job.Args.Test && job.JobRow != nil && job.Attempt >= job.MaxAttempts {
		// The last attempt at a subject test's groups: whoever in them is
		// still unsent will not be, so the test can end (decision 0061).
		err = errors.Join(err, w.giveUpGroups(ctx, job.Args))
	}
	return err
}

// giveUpGroups ends the sending of a mailing's test groups when their
// job will not be tried again: whoever is unsent will not be.
func (w *SendWorker) giveUpGroups(ctx context.Context, a SendArgs) error {
	bg := context.WithoutCancel(ctx)
	return database.WithTenant(bg, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		n, err := messagingdb.New(tx).GiveUpGroups(bg, a.MailingID)
		if err != nil || n == 0 {
			return err
		}
		return audit.Record(bg, tx, audit.Event{
			TenantID: a.TenantID, Action: "mailing.test_groups_failed", EntityType: "mailing", EntityID: a.MailingID,
			Metadata: map[string]any{"not_sent": n},
		})
	})
}

func (w *SendWorker) work(ctx context.Context, args SendArgs) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	pictures := pictureCache{files: w.Files}
	for {
		b, done, err := w.claim(ctx, args)
		if err != nil || done {
			return err
		}
		if b.heldUntil != nil {
			// Not an attempt: River tries again then without counting it.
			return river.JobSnooze(max(time.Until(*b.heldUntil), time.Second))
		}
		if b.inline, err = pictures.inline(ctx, b.picture); err != nil {
			// The recipients taken go back in the queue, as when the
			// provider is down.
			return errors.Join(err, w.requeue(ctx, args, b.recipients))
		}
		if err := w.deliver(ctx, args, b); err != nil {
			return err
		}
	}
}

// requeue puts recipients taken but not sent back in the queue.
func (w *SendWorker) requeue(ctx context.Context, a SendArgs, rs []messagingdb.MailingRecipient) error {
	bg := context.WithoutCancel(ctx)
	return database.WithTenant(bg, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		for _, r := range rs {
			if err := q.Requeue(bg, r.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// pictureCache reads a mailing's picture once per job, not once per batch.
type pictureCache struct {
	files files.Store
	key   string
	data  []byte
}

// inline returns the picture to put inside each message, or nil for none.
func (c *pictureCache) inline(ctx context.Context, p *Picture) ([]Inline, error) {
	if p == nil {
		return nil, nil
	}
	if c.key != p.Key {
		if c.files == nil {
			return nil, errNoPictureFiles
		}
		data, err := c.files.Get(ctx, p.Key)
		if err != nil {
			return nil, fmt.Errorf("messaging: reading a mailing's picture: %w", err)
		}
		c.key, c.data = p.Key, data
	}
	return []Inline{{ContentID: pictureCID, ContentType: "image/jpeg", Data: c.data}}, nil
}

// errNoPictureFiles is returned by the jobs for a mailing with a picture
// on a worker that keeps no files. They are tried again.
var errNoPictureFiles = errors.New("messaging: this worker keeps no files, and the mailing has a picture")

// batch is a set of recipients taken for sending, with what they need.
type batch struct {
	// heldUntil, with no recipients, is when the trial's daily limit lets
	// sending carry on.
	heldUntil *time.Time
	settings  Settings
	// versions are what each variant reads ("a", "b"); winner is the one
	// the rest read, "" until chosen.
	versions   map[string]map[string]Content
	winner     string
	picture    *Picture
	shown      *shownPicture
	inline     []Inline
	recipients []messagingdb.MailingRecipient
	tokens     map[uuid.UUID]string
}

// claim takes the next recipients, or finishes the mailing when there are
// none. done means there is nothing more to do.
func (w *SendWorker) claim(ctx context.Context, a SendArgs) (batch, bool, error) {
	var b batch
	done := false
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		b, done = batch{}, false
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, a.MailingID)
		if errors.Is(err, pgx.ErrNoRows) {
			done = true
			return nil
		}
		if err != nil {
			return err
		}
		switch status := Status(row.Status); {
		case a.Test && status == StatusTesting, !a.Test && status == StatusSending:
		case a.Test && status == StatusSending, a.Test && status == StatusSent:
			// A winner was chosen once the groups were all sent: the
			// rest are another job's.
			done = true
			return nil
		default:
			// Cancelled: whoever an earlier attempt, stopped mid-send, left
			// being sent to may have been sent it, and is marked failed.
			done = true
			_, err := q.FailUnfinished(ctx, a.MailingID)
			return err
		}
		// A workspace Writ suspended sends no more (decision 0077). One
		// whose trial ended mid-send finishes: it was sent while allowed.
		billing, err := tenants.BillingOf(ctx, tx)
		if err != nil {
			return err
		}
		if billing.Suspended() {
			done = true
			return stop(ctx, tx, a, "suspended")
		}
		// Someone who stopped being an owner or admin since sending
		// sends no more.
		roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{a.UserID})
		if err != nil {
			return err
		}
		if role, ok := roles[a.UserID]; !ok || !role.Can(tenants.MailingSend) {
			done = true
			return stop(ctx, tx, a, "not_allowed")
		}
		// During a trial, at most DailyTrialLimit a day (decision 0067):
		// once the day's are sent, the job waits for the next day.
		size := sendBatch
		room, dayEnds, limited, err := dailyRoom(ctx, tx, w.now())
		if err != nil {
			return err
		}
		if limited && room == 0 {
			b.heldUntil = &dayEnds
			return q.SetHeldUntil(ctx, messagingdb.SetHeldUntilParams{ID: a.MailingID, HeldUntil: &dayEnds})
		}
		if limited {
			size = min(size, room)
		}
		if err := q.SetHeldUntil(ctx, messagingdb.SetHeldUntilParams{ID: a.MailingID}); err != nil {
			return err
		}
		ids, err := q.NextQueued(ctx, messagingdb.NextQueuedParams{MailingID: a.MailingID, Batch: int32(size), TestOnly: a.Test}) //nolint:gosec // at most sendBatch
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			done = true
			if _, err := q.FailUnfinished(ctx, a.MailingID); err != nil {
				return err
			}
			if a.Test {
				// The groups are sent; the mailing waits for its winner.
				return nil
			}
			_, err := q.FinishSending(ctx, a.MailingID)
			return err
		}
		b.tokens = make(map[uuid.UUID]string, len(ids))
		hashes := make([][]byte, len(ids))
		for i, id := range ids {
			token, hash, err := linktoken.New()
			if err != nil {
				return err
			}
			b.tokens[id], hashes[i] = token, hash
		}
		if b.recipients, err = q.Claim(ctx, messagingdb.ClaimParams{Ids: ids, Hashes: hashes}); err != nil {
			return err
		}
		settings, err := q.GetMailSettings(ctx)
		if err != nil {
			return err
		}
		b.settings = toSettings(settings)
		if b.settings.SendFrom, err = sendingAddress(ctx, q); err != nil {
			return err
		}
		mailing := toMailing(row, nil)
		b.versions = map[string]map[string]Content{VariantA: versionsFor(mailing, VariantA), VariantB: versionsFor(mailing, VariantB)}
		if mailing.Winner != nil {
			b.winner = mailing.Winner.Variant
		}
		b.picture, b.shown = mailing.Picture, pictureOf(mailing)
		return nil
	})
	return b, done, err
}

// stop cancels the rest of a mailing that can no longer be sent.
func stop(ctx context.Context, tx pgx.Tx, a SendArgs, why string) error {
	q := messagingdb.New(tx)
	n, err := q.CancelQueued(ctx, a.MailingID)
	if err != nil {
		return err
	}
	if _, err := q.CancelSending(ctx, a.MailingID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: a.TenantID, Action: "mailing.cancelled", EntityType: "mailing", EntityID: a.MailingID,
		Metadata: map[string]any{"not_sent": n, "reason": why},
	})
}

// deliver sends a batch, recording each result as it comes. If the
// provider fails in a way that may pass, the recipients not yet sent go
// back in the queue and the job is tried again later.
func (w *SendWorker) deliver(ctx context.Context, a SendArgs, b batch) error {
	for i, r := range b.recipients {
		l := unsubscribeLinks(w.Mailer.APIURL, w.Mailer.WebURL, r.Language, b.tokens[r.ID])
		variant := b.winner
		if r.Variant != nil {
			variant = *r.Variant
		}
		versions, ok := b.versions[variant]
		if !ok {
			versions = b.versions[VariantA]
		}
		msg := render(versions, r.Language, b.settings, l.Page, false, w.Mailer.TrackClicks, b.shown)
		providerID, err := w.Mailer.Sender.Send(ctx, Email{
			From: w.Mailer.fromFor(b.settings), FromName: b.settings.FromName, ReplyTo: b.settings.ReplyTo, To: r.Email,
			Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML, Unsubscribe: l.OneClick, Inline: b.inline,
			Tags: map[string]string{"tenant": a.TenantID.String(), "mailing": a.MailingID.String(), "recipient": r.ID.String()},
		})
		if err != nil && !errors.Is(err, ErrRejected) {
			// Recorded even if the job's own time is up.
			bg := context.WithoutCancel(ctx)
			requeueErr := database.WithTenant(bg, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
				q := messagingdb.New(tx)
				for _, rest := range b.recipients[i:] {
					if err := q.Requeue(bg, rest.ID); err != nil {
						return err
					}
				}
				return nil
			})
			return errors.Join(fmt.Errorf("messaging: sending: %w", err), requeueErr)
		}
		// Recorded even if the job's own time is up: the message went.
		bg := context.WithoutCancel(ctx)
		markErr := database.WithTenant(bg, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
			q := messagingdb.New(tx)
			if err != nil {
				return q.MarkFailed(bg, r.ID)
			}
			return q.MarkSent(bg, messagingdb.MarkSentParams{ID: r.ID, ProviderID: &providerID})
		})
		if markErr != nil {
			return markErr
		}
	}
	return nil
}

// TestArgs is the job that sends a test of a mailing to the person who
// asked for it.
type TestArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MailingID uuid.UUID `json:"mailing_id"`
	UserID    uuid.UUID `json:"user_id"`
}

// Kind is the job's name.
func (TestArgs) Kind() string { return "mailing.test" }

// InsertOpts tries a test three times.
func (TestArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// TestWorker sends a test.
type TestWorker struct {
	river.WorkerDefaults[TestArgs]
	DB     DB
	Mailer Mailer
	// Files holds mailings' pictures, as SendWorker's.
	Files files.Store
}

// Work sends one message per language the mailing is written in, to the
// asker's verified address as it is now.
func (w *TestWorker) Work(ctx context.Context, job *river.Job[TestArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var to string
	var settings Settings
	var mailing Mailing
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailing(ctx, a.MailingID)
		if err != nil {
			return err
		}
		s, err := q.GetMailSettings(ctx)
		if err != nil {
			return err
		}
		people, err := auth.People(ctx, tx, []uuid.UUID{a.UserID})
		if err != nil {
			return err
		}
		if p, ok := people[a.UserID]; ok && p.Email != nil {
			to = *p.Email
		}
		mailing = toMailing(row, nil)
		settings = toSettings(s)
		settings.SendFrom, err = sendingAddress(ctx, q)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && to == "") {
		return nil
	}
	if err != nil {
		return err
	}
	pictures := pictureCache{files: w.Files}
	inline, err := pictures.inline(ctx, mailing.Picture)
	if err != nil {
		return err
	}
	variants := []string{VariantA}
	if mailing.Test != nil {
		// With a subject test, each subject is tried (decision 0061).
		variants = append(variants, VariantB)
	}
	for _, variant := range variants {
		versions := versionsFor(mailing, variant)
		for _, lang := range []string{"en", "fr"} {
			if _, ok := versions[lang]; !ok {
				continue
			}
			// A test's unsubscribe link leads to a page that says it is not
			// a real one.
			l := unsubscribeLinks(w.Mailer.APIURL, w.Mailer.WebURL, lang, "test")
			msg := render(versions, lang, settings, l.Page, true, false, pictureOf(mailing))
			_, err := w.Mailer.Sender.Send(ctx, Email{
				From: w.Mailer.fromFor(settings), FromName: settings.FromName, ReplyTo: settings.ReplyTo, To: to,
				Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML, Inline: inline,
				Tags: map[string]string{"tenant": a.TenantID.String(), "mailing": a.MailingID.String()},
			})
			if err != nil && !errors.Is(err, ErrRejected) {
				return err
			}
		}
	}
	return nil
}

func versionsOf(m Mailing) map[string]Content {
	out := map[string]Content{}
	if m.EN != nil {
		out["en"] = *m.EN
	}
	if m.FR != nil {
		out["fr"] = *m.FR
	}
	return out
}
