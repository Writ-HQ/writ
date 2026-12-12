package gatherings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The emails about events. Each job names the tenant and an answer or an
// event, and nothing else. They are messages the person asked for, so
// they need no consent to email and carry no unsubscribe link; an address
// the provider reported as bounced or complained about gets none. Nothing
// a stranger typed is in them, not even their name.

var errNoMailer = errors.New("gatherings: this worker has no mail provider (MAIL_FROM)")

// ReminderWindow is how long before an event starts its reminder goes.
const ReminderWindow = 24 * time.Hour

// LinkArgs is the job that sends the link to confirm an answer given on
// an event's page.
type LinkArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	RSVPID   uuid.UUID `json:"rsvp_id"`
}

// Kind is the job's name.
func (LinkArgs) Kind() string { return "event.link" }

// InsertOpts tries for a few hours.
func (LinkArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// LinkWorker sends confirmation links.
type LinkWorker struct {
	river.WorkerDefaults[LinkArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

// Work makes the answer's token and sends the link, once. An answer
// confirmed, too old or already sent to is left alone.
func (w *LinkWorker) Work(ctx context.Context, job *river.Job[LinkArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	token, hash, err := linktoken.New()
	if err != nil {
		return err
	}
	var notice messaging.Notice
	var settings *messaging.Settings
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		answer, err := q.GetAnyRsvpForUpdate(ctx, a.RSVPID)
		if err != nil {
			return err
		}
		n, err := q.SetPendingToken(ctx, gatheringsdb.SetPendingTokenParams{ID: answer.ID, TokenHash: hash})
		if err != nil || n == 0 {
			return err
		}
		event, err := q.GetAnyEvent(ctx, answer.EventID)
		if err != nil {
			return err
		}
		if settings, err = messaging.SettingsFor(ctx, tx); err != nil || settings == nil {
			return err
		}
		language := deref(answer.Language)
		words := wordsIn(language)
		fill := strings.NewReplacer("{organisation}", settings.FromName, "{title}", title(event.TitleEn, event.TitleFr, language))
		notice = messaging.Notice{
			To: deref(answer.Email), Language: language,
			Subject:    fill.Replace(words.linkSubject),
			Paragraphs: []string{words.hello, fill.Replace(words.linkAsked)},
			Link:       w.Mailer.WebURL + "/" + language + "/events/confirm?" + url.Values{"token": {token}}.Encode(),
			LinkText:   words.linkButton,
			After:      []string{words.linkIgnore},
			Tags:       map[string]string{"tenant": a.TenantID.String(), "event_rsvp": answer.ID.String()},
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (notice.To == "" || settings == nil)) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := w.Mailer.SendNotice(ctx, *settings, notice); err != nil {
		if errors.Is(err, messaging.ErrRejected) {
			return nil
		}
		return err
	}
	bg := context.WithoutCancel(ctx)
	return database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
		return gatheringsdb.New(tx).MarkLinkSent(bg, a.RSVPID)
	})
}

// About says what a notice to someone who answered is about.
type About string

// The notices.
const (
	NoticeGoing      About = "going"
	NoticeWaitlisted About = "waitlisted"
	NoticePromoted   About = "promoted"
)

// NoticeArgs is the job that tells someone where their answer stands:
// going, on the waitlist, or moved off it.
type NoticeArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	RSVPID   uuid.UUID `json:"rsvp_id"`
	About    About     `json:"about"`
}

// Kind is the job's name.
func (NoticeArgs) Kind() string { return "event.notice" }

// InsertOpts tries for a few hours.
func (NoticeArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// NoticeWorker sends those notices.
type NoticeWorker struct {
	river.WorkerDefaults[NoticeArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

// Work sends the notice if the answer still stands as it says, and the
// event is still on.
func (w *NoticeWorker) Work(ctx context.Context, job *river.Job[NoticeArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	want := Going
	if a.About == NoticeWaitlisted {
		want = Waitlisted
	}
	var out []outgoing
	var settings *messaging.Settings
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		answer, err := q.GetAnyRsvp(ctx, a.RSVPID)
		if err != nil {
			return err
		}
		event, err := q.GetAnyEvent(ctx, answer.EventID)
		if err != nil {
			return err
		}
		if Status(answer.Status) != want || event.DeletedAt != nil || event.CancelledAt != nil || !event.EndsAt.After(time.Now()) {
			return nil
		}
		settings, out, err = prepareNotices(ctx, tx, a.TenantID, event, []gatheringsdb.EventRsvp{answer}, string(a.About))
		return err
	})
	return sendNotices(ctx, w.Mailer, w.DB, a.TenantID, settings, out, err, nil)
}

// CancelledArgs is the job that tells those going and waitlisted that an
// event is cancelled.
type CancelledArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	EventID  uuid.UUID `json:"event_id"`
}

// Kind is the job's name.
func (CancelledArgs) Kind() string { return "event.cancelled" }

// InsertOpts tries for a few hours.
func (CancelledArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// CancelledWorker sends those notices.
type CancelledWorker struct {
	river.WorkerDefaults[CancelledArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

// Work tells each person once: a try after a failure starts again from
// the beginning, so a provider that fails part way may send some twice.
func (w *CancelledWorker) Work(ctx context.Context, job *river.Job[CancelledArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var out []outgoing
	var settings *messaging.Settings
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		event, err := q.GetAnyEvent(ctx, a.EventID)
		if err != nil {
			return err
		}
		if event.DeletedAt != nil || event.CancelledAt == nil {
			return nil
		}
		answers, err := q.ToTellOfCancelling(ctx, a.EventID)
		if err != nil {
			return err
		}
		settings, out, err = prepareNotices(ctx, tx, a.TenantID, event, answers, "cancelled")
		return err
	})
	return sendNotices(ctx, w.Mailer, w.DB, a.TenantID, settings, out, err, nil)
}

// ReminderScanArgs is the periodic job that finds the events starting
// within ReminderWindow, in every tenant, and queues their reminders. It
// runs every hour.
type ReminderScanArgs struct{}

// Kind is the job's name.
func (ReminderScanArgs) Kind() string { return "event.reminder_scan" }

// ReminderScanJob is the periodic job for the worker's client.
func ReminderScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return ReminderScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// ReminderScanWorker queues a reminders job for each event starting soon.
type ReminderScanWorker struct {
	river.WorkerDefaults[ReminderScanArgs]
	DB database.Beginner
}

// Work queues the events' jobs, at most one waiting for each event.
func (w *ReminderScanWorker) Work(ctx context.Context, _ *river.Job[ReminderScanArgs]) error {
	now := time.Now()
	var due []gatheringsdb.EventsStartingBetweenRow
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		due, err = gatheringsdb.New(tx).EventsStartingBetween(ctx, gatheringsdb.EventsStartingBetweenParams{FromAt: now, UntilAt: now.Add(ReminderWindow)})
		return err
	})
	if err != nil {
		return fmt.Errorf("gatherings: finding events starting soon: %w", err)
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, d := range due {
		if _, err := client.Insert(ctx, RemindersArgs{TenantID: d.TenantID, EventID: d.EventID}, nil); err != nil {
			return fmt.Errorf("gatherings: queueing an event's reminders: %w", err)
		}
	}
	return nil
}

// RemindersArgs is one event's reminders.
type RemindersArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	EventID  uuid.UUID `json:"event_id"`
}

// Kind is the job's name.
func (RemindersArgs) Kind() string { return "event.reminders" }

// InsertOpts keeps one such job at a time for each event.
func (RemindersArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// RemindersWorker reminds those going to an event, once each.
type RemindersWorker struct {
	river.WorkerDefaults[RemindersArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

// Work reminds everyone going not yet reminded, if the event is still on
// and has not started, and the workspace is not read-only. Each reminder
// is recorded as it goes.
func (w *RemindersWorker) Work(ctx context.Context, job *river.Job[RemindersArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	now := time.Now()
	var out []outgoing
	var settings *messaging.Settings
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		event, err := q.GetAnyEvent(ctx, a.EventID)
		if err != nil {
			return err
		}
		if event.DeletedAt != nil || event.CancelledAt != nil || !event.StartsAt.After(now) || event.StartsAt.After(now.Add(ReminderWindow)) {
			return nil
		}
		readOnly, err := tenants.ReadOnlyNow(ctx, tx, now)
		if err != nil || readOnly {
			return err
		}
		answers, err := q.ToRemind(ctx, a.EventID)
		if err != nil {
			return err
		}
		settings, out, err = prepareNotices(ctx, tx, a.TenantID, event, answers, "reminder")
		return err
	})
	return sendNotices(ctx, w.Mailer, w.DB, a.TenantID, settings, out, err, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
		n, err := gatheringsdb.New(tx).MarkReminded(ctx, id)
		return n > 0, err
	})
}

// outgoing is one email to send, for one answer.
type outgoing struct {
	rsvpID uuid.UUID
	notice messaging.Notice
}

// prepareNotices writes the notice of the kind for each answer whose person has
// an address the provider has not refused. It returns the tenant's mail
// settings, or nil without them.
func prepareNotices(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, event gatheringsdb.Event, answers []gatheringsdb.EventRsvp, kind string) (*messaging.Settings, []outgoing, error) {
	settings, err := messaging.SettingsFor(ctx, tx)
	if err != nil || settings == nil || len(answers) == 0 {
		return settings, nil, err
	}
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]uuid.UUID, 0, len(answers))
	for _, a := range answers {
		if a.PersonID.Valid {
			ids = append(ids, a.PersonID.UUID)
		}
	}
	people, err := contacts.EmailableByID(ctx, tx, ids)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[uuid.UUID]contacts.Emailable, len(people))
	for _, p := range people {
		byID[p.ID] = p
	}
	var out []outgoing
	for _, a := range answers {
		p, ok := byID[a.PersonID.UUID]
		if !ok || p.Email == "" {
			continue
		}
		suppressed, err := messaging.Suppressed(ctx, tx, tenantID, p.Email)
		if err != nil {
			return nil, nil, err
		}
		if suppressed {
			continue
		}
		language := deref(a.Language)
		if language == "" {
			language = "en"
			if p.Language == contacts.LanguageFrench {
				language = "fr"
			}
		}
		out = append(out, outgoing{rsvpID: a.ID, notice: noticeFor(*settings, event, kind, language, loc, p.Email, tenantID, a.ID)})
	}
	return settings, out, nil
}

// sendNotices sends the notices prepared (err is preparing's). record, if
// not nil, is called in its own transaction before each one goes, and
// one it reports as already done is skipped.
func sendNotices(ctx context.Context, m messaging.Mailer, db database.Beginner, tenantID uuid.UUID, settings *messaging.Settings, out []outgoing, err error,
	record func(context.Context, pgx.Tx, uuid.UUID) (bool, error)) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || settings == nil {
		return err
	}
	for _, o := range out {
		if record != nil {
			var fresh bool
			if err := database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
				var err error
				fresh, err = record(ctx, tx, o.rsvpID)
				return err
			}); err != nil {
				return err
			}
			if !fresh {
				continue
			}
		}
		if _, err := m.SendNotice(ctx, *settings, o.notice); err != nil && !errors.Is(err, messaging.ErrRejected) {
			return err
		}
	}
	return nil
}

// The words of the emails, in each language.
type words struct {
	hello                                          string
	linkSubject, linkAsked, linkButton, linkIgnore string
	goingSubject, going                            string
	waitlistedSubject, waitlisted                  string
	promotedSubject, promoted                      string
	reminderSubject, reminder                      string
	cancelledSubject, cancelled, sorry             string
	when, where, join, joinButton, cannotCome      string
}

var allWords = map[string]words{
	"en": {
		hello:             "Hello,",
		linkSubject:       "Confirm you are coming: {title}",
		linkAsked:         "You told {organisation} you are coming to “{title}”. To confirm, use this link within 7 days.",
		linkButton:        "Confirm",
		linkIgnore:        "If you did not ask for this, ignore this email. Nothing will be kept.",
		goingSubject:      "You are going: {title}",
		going:             "Your place at “{title}” is confirmed.",
		waitlistedSubject: "You are on the waitlist: {title}",
		waitlisted:        "“{title}” is full, so you are on its waitlist. If a place opens up, we will email you.",
		promotedSubject:   "A place opened up: {title}",
		promoted:          "A place opened up at “{title}”, and it is yours.",
		reminderSubject:   "Reminder: {title}",
		reminder:          "This is a reminder that “{title}” is coming up soon.",
		cancelledSubject:  "Cancelled: {title}",
		cancelled:         "“{title}”, planned for {when}, is cancelled.",
		sorry:             "We are sorry for the trouble.",
		when:              "When: {when}",
		where:             "Where: {place}",
		join:              "It can be joined online with the link below.",
		joinButton:        "Join online",
		cannotCome:        "If you can no longer come, reply to this email to let {organisation} know.",
	},
	"fr": {
		hello:             "Bonjour,",
		linkSubject:       "Confirmez votre présence : {title}", //nolint:misspell // French
		linkAsked:         "Vous avez indiqué à {organisation} que vous serez présent à « {title} ». Pour le confirmer, utilisez ce lien d’ici 7 jours.",
		linkButton:        "Confirmer",
		linkIgnore:        "Si vous n’avez rien demandé, ignorez ce courriel. Rien ne sera conservé.",
		goingSubject:      "Votre présence est confirmée : {title}", //nolint:misspell // French
		going:             "Votre place à « {title} » est confirmée.",
		waitlistedSubject: "Vous êtes sur la liste d’attente : {title}",
		waitlisted:        "« {title} » est complet; vous êtes donc sur sa liste d’attente. Si une place se libère, nous vous écrirons.",
		promotedSubject:   "Une place s’est libérée : {title}",
		promoted:          "Une place s’est libérée à « {title} », et elle est à vous.",
		reminderSubject:   "Rappel : {title}",
		reminder:          "Ceci est un rappel : « {title} » aura lieu bientôt.",
		cancelledSubject:  "Annulé : {title}",
		cancelled:         "« {title} », prévu le {when}, est annulé.",
		sorry:             "Nous sommes désolés du dérangement.",
		when:              "Quand : {when}",
		where:             "Où : {place}",
		join:              "Vous pouvez y participer en ligne avec le lien ci-dessous.",
		joinButton:        "Participer en ligne",
		cannotCome:        "Si vous ne pouvez plus venir, répondez à ce courriel pour en informer {organisation}.",
	},
}

func wordsIn(language string) words {
	if w, ok := allWords[language]; ok {
		return w
	}
	return allWords["en"]
}

// noticeFor writes one notice: kind is going, waitlisted, promoted,
// reminder or cancelled.
func noticeFor(settings messaging.Settings, event gatheringsdb.Event, kind, language string, loc *time.Location,
	to string, tenantID, rsvpID uuid.UUID) messaging.Notice {
	w := wordsIn(language)
	fill := strings.NewReplacer(
		"{organisation}", settings.FromName, "{title}", title(event.TitleEn, event.TitleFr, language),
		"{when}", WhenText(language, event.StartsAt, event.EndsAt, loc), "{place}", event.Place,
	)
	subject := map[string]string{
		"going": w.goingSubject, "waitlisted": w.waitlistedSubject, "promoted": w.promotedSubject,
		"reminder": w.reminderSubject, "cancelled": w.cancelledSubject,
	}[kind]
	opening := map[string]string{
		"going": w.going, "waitlisted": w.waitlisted, "promoted": w.promoted, "reminder": w.reminder, "cancelled": w.cancelled,
	}[kind]
	n := messaging.Notice{
		To: to, Language: language, Subject: fill.Replace(subject),
		Paragraphs: []string{w.hello, fill.Replace(opening)},
		Tags:       map[string]string{"tenant": tenantID.String(), "event_rsvp": rsvpID.String()},
	}
	switch kind {
	case "cancelled":
		n.Paragraphs = append(n.Paragraphs, w.sorry)
	case "waitlisted":
		n.Paragraphs = append(n.Paragraphs, fill.Replace(w.when))
	default:
		n.Paragraphs = append(n.Paragraphs, fill.Replace(w.when))
		if event.Place != "" {
			n.Paragraphs = append(n.Paragraphs, fill.Replace(w.where))
		}
		if event.OnlineUrl != "" {
			n.Paragraphs = append(n.Paragraphs, w.join)
			n.Link, n.LinkText = event.OnlineUrl, w.joinButton
		}
		n.After = []string{fill.Replace(w.cannotCome)}
	}
	return n
}

var (
	weekdaysEN = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	weekdaysFR = [7]string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	monthsEN   = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	monthsFR   = [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
)

// WhenText writes out when an event is, on the workspace's clock, in the
// language: "Monday, December 14, 2026, from 7:00 p.m. to 9:00 p.m. EST",
// "lundi 14 décembre 2026, de 19 h à 21 h HNE"; an event over several
// days gives both days.
func WhenText(language string, start, end time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	s, e := start.In(loc), end.In(loc)
	zone := s.Format("MST")
	sameDay := s.Year() == e.Year() && s.YearDay() == e.YearDay()
	if language == "fr" {
		if sameDay {
			return dayFR(s) + ", de " + clockFR(s) + " à " + clockFR(e) + " " + zone
		}
		return "du " + dayFR(s) + ", " + clockFR(s) + ", au " + dayFR(e) + ", " + clockFR(e) + " " + zone
	}
	if sameDay {
		return dayEN(s) + ", from " + clockEN(s) + " to " + clockEN(e) + " " + zone
	}
	return "from " + dayEN(s) + ", " + clockEN(s) + ", to " + dayEN(e) + ", " + clockEN(e) + " " + zone
}

func dayEN(t time.Time) string {
	return weekdaysEN[t.Weekday()] + ", " + monthsEN[t.Month()-1] + " " + strconv.Itoa(t.Day()) + ", " + strconv.Itoa(t.Year())
}

func dayFR(t time.Time) string {
	day := strconv.Itoa(t.Day())
	if t.Day() == 1 {
		day = "1er"
	}
	return weekdaysFR[t.Weekday()] + " " + day + " " + monthsFR[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

// clockEN is "7:00 p.m.", as the Canadian Press writes it.
func clockEN(t time.Time) string {
	h, suffix := t.Hour(), "a.m."
	if h >= 12 {
		suffix = "p.m."
	}
	if h = h % 12; h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d:%02d %s", h, t.Minute(), suffix)
}

// clockFR is "19 h" or "19 h 30", as Quebec writes it.
func clockFR(t time.Time) string {
	if t.Minute() == 0 {
		return fmt.Sprintf("%d h", t.Hour())
	}
	return fmt.Sprintf("%d h %02d", t.Hour(), t.Minute())
}
