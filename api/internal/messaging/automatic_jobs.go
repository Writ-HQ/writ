package messaging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The jobs that send automatic messages (decision 0051). Each message is
// recorded in automatic_sends before it goes, under a key for its
// occasion, so it is sent at most once however often a job runs.

// Automatic messages to people go out between these hours on the
// tenant's clock: a birthday email at 3 a.m. would be odd.
const (
	automaticFirstHour = 9
	automaticLastHour  = 20
)

// WelcomeArgs is the job that welcomes someone who confirmed a signup
// form. It names the tenant, the person and the signup, nothing else.
type WelcomeArgs struct {
	TenantID     uuid.UUID `json:"tenant_id"`
	PersonID     uuid.UUID `json:"person_id"`
	SubmissionID uuid.UUID `json:"submission_id"`
}

// Kind is the job's name.
func (WelcomeArgs) Kind() string { return "automatic.welcome" }

// InsertOpts tries for a day: a provider that is down delays the welcome.
func (WelcomeArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// WelcomeWorker sends the welcome.
type WelcomeWorker struct {
	river.WorkerDefaults[WelcomeArgs]
	DB     DB
	Mailer Mailer
}

// Work sends the welcome if the switch is still on and the person may be
// emailed.
func (w *WelcomeWorker) Work(ctx context.Context, job *river.Job[WelcomeArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	return w.Mailer.sendToPeople(ctx, w.DB, a.TenantID, AutomaticWelcome, func(ctx context.Context, tx pgx.Tx, _ messagingdb.AutomaticMessage) ([]personOccasion, error) {
		people, err := contacts.EmailableByID(ctx, tx, []uuid.UUID{a.PersonID})
		if err != nil {
			return nil, err
		}
		out := make([]personOccasion, len(people))
		for i, p := range people {
			out[i] = personOccasion{person: p, occasion: "signup:" + a.SubmissionID.String()}
		}
		return out, nil
	})
}

// AutomaticScanArgs is the periodic job that starts each tenant's daily
// work for the switches that are on. It runs every hour.
type AutomaticScanArgs struct{}

// Kind is the job's name.
func (AutomaticScanArgs) Kind() string { return "automatic.scan" }

// AutomaticScanJob is the periodic job for the worker's client.
func AutomaticScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return AutomaticScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// AutomaticScanWorker finds the switches that are on and queues a job for
// each tenant and switch that runs every day.
type AutomaticScanWorker struct {
	river.WorkerDefaults[AutomaticScanArgs]
	DB DB
}

// Work queues the tenants' jobs, at most one waiting for each tenant and
// switch.
func (w *AutomaticScanWorker) Work(ctx context.Context, _ *river.Job[AutomaticScanArgs]) error {
	var on []messagingdb.AutomaticMessagesOnRow
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		on, err = messagingdb.New(tx).AutomaticMessagesOn(ctx)
		return err
	})
	if err != nil {
		return wrap("finding the switches that are on", err)
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, s := range on {
		kind := AutomaticKind(s.Kind)
		if kind != AutomaticBirthday && kind != AutomaticCaseQuiet && kind != AutomaticMembershipEnding {
			continue
		}
		if _, err := client.Insert(ctx, AutomaticDailyArgs{TenantID: s.TenantID, Switch: kind}, nil); err != nil {
			return wrap("queueing a tenant's automatic messages", err)
		}
	}
	return nil
}

// AutomaticDailyArgs is one tenant's work for one switch that runs every
// day: birthdays, reminders about quiet cases, or memberships ending.
type AutomaticDailyArgs struct {
	TenantID uuid.UUID     `json:"tenant_id"`
	Switch   AutomaticKind `json:"switch"`
}

// Kind is the job's name.
func (AutomaticDailyArgs) Kind() string { return "automatic.daily" }

// InsertOpts keeps one such job at a time for each tenant and switch, so
// a slow hour does not pile them up.
func (AutomaticDailyArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// QuietCase is a case that has gone quiet: package cases gives them
// (cases.QuietAssignedCases), and the worker passes that function in, as
// cases cannot be imported here.
type QuietCase struct {
	ID         uuid.UUID
	Number     int64
	AssigneeID uuid.UUID
	QuietSince time.Time
}

// MembershipReminder is a member to remind that their membership ends:
// package memberships gives them (memberships.RemindersOn), and the worker
// passes that function in.
type MembershipReminder struct {
	PersonID uuid.UUID
	// NameEN and NameFR are the membership type's name in each language
	// (the other language's when it has none in one).
	NameEN, NameFR string
	EndsOn         time.Time
	// Occasion makes the reminder once.
	Occasion string
}

// AutomaticDailyWorker sends a tenant's birthday emails, case reminders
// or membership reminders.
type AutomaticDailyWorker struct {
	river.WorkerDefaults[AutomaticDailyArgs]
	DB     DB
	Mailer Mailer
	// QuietCases lists the tenant's quiet cases inside tx.
	QuietCases func(ctx context.Context, tx pgx.Tx) ([]QuietCase, error)
	// MembershipReminders lists the reminders due on a day of the tenant's
	// clock inside tx.
	MembershipReminders func(ctx context.Context, tx pgx.Tx, today time.Time) ([]MembershipReminder, error)
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Work does the day's sending once it is morning on the tenant's clock,
// and nothing outside the sending hours.
func (w *AutomaticDailyWorker) Work(ctx context.Context, job *river.Job[AutomaticDailyArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	a := job.Args
	switch a.Switch {
	case AutomaticBirthday:
		return w.Mailer.sendToPeople(ctx, w.DB, a.TenantID, AutomaticBirthday, func(ctx context.Context, tx pgx.Tx, row messagingdb.AutomaticMessage) ([]personOccasion, error) {
			local, ok, err := sendingHours(ctx, tx, now)
			if err != nil || !ok || !row.BirthdayFieldID.Valid {
				return nil, err
			}
			people, err := contacts.BirthdaysOn(ctx, tx, row.BirthdayFieldID.UUID, local)
			if errors.Is(err, contacts.ErrNotFound) {
				// The field has been deleted: nobody has a birthday.
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			out := make([]personOccasion, len(people))
			for i, p := range people {
				out[i] = personOccasion{person: p, occasion: "birthday:" + strconv.Itoa(local.Year())}
			}
			return out, nil
		})
	case AutomaticCaseQuiet:
		return w.remindQuietCases(ctx, a.TenantID, now)
	case AutomaticMembershipEnding:
		if w.MembershipReminders == nil {
			return nil
		}
		return w.Mailer.sendToPeople(ctx, w.DB, a.TenantID, AutomaticMembershipEnding, func(ctx context.Context, tx pgx.Tx, _ messagingdb.AutomaticMessage) ([]personOccasion, error) {
			local, ok, err := sendingHours(ctx, tx, now)
			if err != nil || !ok {
				return nil, err
			}
			due, err := w.MembershipReminders(ctx, tx, time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC))
			if err != nil || len(due) == 0 {
				return nil, err
			}
			ids := make([]uuid.UUID, len(due))
			for i, d := range due {
				ids[i] = d.PersonID
			}
			people, err := contacts.EmailableByID(ctx, tx, ids)
			if err != nil {
				return nil, err
			}
			byID := make(map[uuid.UUID]contacts.Emailable, len(people))
			for _, p := range people {
				byID[p.ID] = p
			}
			out := make([]personOccasion, 0, len(due))
			for _, d := range due {
				p, ok := byID[d.PersonID]
				if !ok {
					continue
				}
				out = append(out, personOccasion{person: p, occasion: d.Occasion, fields: membershipFields(d)})
			}
			return out, nil
		})
	default:
		return nil
	}
}

// sendingHours says whether it is within the sending hours on the tenant's
// clock, and what the time is there.
func sendingHours(ctx context.Context, tx pgx.Tx, now time.Time) (time.Time, bool, error) {
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return time.Time{}, false, err
	}
	local := now.In(loc)
	return local, local.Hour() >= automaticFirstHour && local.Hour() <= automaticLastHour, nil
}

// personOccasion is someone to send a switch's message to, and the
// occasion that makes it once.
type personOccasion struct {
	person   contacts.Emailable
	occasion string
	// fields fill the message's other fields, by language.
	fields map[string]map[string]string
}

// membershipFields are the membership reminder's fields in each language:
// the type's name and its last day written out.
func membershipFields(d MembershipReminder) map[string]map[string]string {
	return map[string]map[string]string{
		"en": {MembershipField: d.NameEN, EndDateField: expiryDate("en", d.EndsOn, time.UTC)},
		"fr": {MembershipField: d.NameFR, EndDateField: expiryDate("fr", d.EndsOn, time.UTC)},
	}
}

// sendToPeople sends a switch's own message to the people find returns,
// if the switch is on and the tenant's mail settings are set. Only people
// who have opted in to email are sent it, and never to an address that
// bounced or complained.
func (m Mailer) sendToPeople(ctx context.Context, db DB, tenantID uuid.UUID, kind AutomaticKind,
	find func(context.Context, pgx.Tx, messagingdb.AutomaticMessage) ([]personOccasion, error)) error {
	var settings Settings
	var message AutomaticMessage
	var toSend []automaticSend
	err := database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetAutomaticMessage(ctx, string(kind))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		message = toAutomatic(row)
		if !message.Enabled || (message.EN == nil && message.FR == nil) {
			return nil
		}
		// Nothing goes out for a workspace whose trial has ended (decision
		// 0064); the switch stays on for when it pays.
		if readOnly, err := tenants.ReadOnlyNow(ctx, tx, time.Now()); err != nil || readOnly {
			return err
		}
		s, err := SettingsFor(ctx, tx)
		if err != nil || s == nil {
			return err
		}
		settings = *s
		found, err := find(ctx, tx, row)
		if err != nil {
			return err
		}
		for _, f := range found {
			if !reachable(f.person, true) {
				continue
			}
			suppressed, err := q.SuppressedAmong(ctx, [][]byte{addressHash(tenantID, f.person.Email)})
			if err != nil {
				return err
			}
			if len(suppressed) > 0 {
				continue
			}
			token, hash, err := linktoken.New()
			if err != nil {
				return err
			}
			lang := recipientLanguage(f.person.Language, message.EN != nil, message.FR != nil)
			id, err := q.StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(kind), Occasion: f.occasion, PersonID: uuid.NullUUID{UUID: f.person.ID, Valid: true},
				Email: f.person.Email, Language: lang, UnsubscribeTokenHash: hash,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // sent already, or being sent
			}
			if err != nil {
				return err
			}
			toSend = append(toSend, automaticSend{id: id, to: f.person.Email, language: lang, token: token, firstName: f.person.FirstName, fields: f.fields})
		}
		return nil
	})
	if err != nil {
		return wrap("preparing automatic messages", err)
	}
	versions := map[string]Content{}
	if message.EN != nil {
		versions["en"] = *message.EN
	}
	if message.FR != nil {
		versions["fr"] = *message.FR
	}
	for i, s := range toSend {
		l := unsubscribeLinks(m.APIURL, m.WebURL, s.language, s.token)
		msg := render(personalise(versions, s.firstName, s.fields), s.language, settings, l.Page, false, m.TrackClicks, nil)
		providerID, sendErr := m.Sender.Send(ctx, Email{
			From: m.fromFor(settings), FromName: settings.FromName, ReplyTo: settings.ReplyTo, To: s.to,
			Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML, Unsubscribe: l.OneClick,
			Tags: map[string]string{"tenant": tenantID.String(), "automatic": string(kind), "recipient": s.id.String()},
		})
		if err := finishSend(ctx, db, tenantID, kind, s.id, providerID, sendErr); err != nil {
			// The rest wait for the next attempt.
			return errors.Join(err, putBack(ctx, db, tenantID, toSend[i+1:]))
		}
	}
	return nil
}

type automaticSend struct {
	id        uuid.UUID
	to        string
	language  string
	token     string
	firstName string
	fields    map[string]map[string]string
}

// finishSend records what happened to one message. A message the provider
// could not take for now is tried again on the job's next attempt, and
// the error is returned so that there is one.
func finishSend(ctx context.Context, db DB, tenantID uuid.UUID, kind AutomaticKind, id uuid.UUID, providerID string, sendErr error) error {
	// Recorded even if the job's own time is up: the message went.
	bg := context.WithoutCancel(ctx)
	status := "sent"
	switch {
	case errors.Is(sendErr, ErrRejected):
		status = "failed"
	case sendErr != nil:
		status = "retry"
	}
	err := database.WithSystem(bg, db, tenantID, func(tx pgx.Tx) error {
		var pid *string
		if status == "sent" {
			pid = &providerID
		}
		if err := messagingdb.New(tx).FinishAutomaticSend(bg, messagingdb.FinishAutomaticSendParams{ID: id, Status: status, ProviderID: pid}); err != nil {
			return err
		}
		if status != "sent" {
			return nil
		}
		return audit.Record(bg, tx, audit.Event{
			TenantID: tenantID, Action: "automatic_message.sent", EntityType: "automatic_send", EntityID: id,
			Metadata: map[string]any{"kind": string(kind)},
		})
	})
	if err != nil {
		return wrap("recording an automatic message", err)
	}
	if status == "retry" {
		return fmt.Errorf("messaging: sending an automatic message: %w", sendErr)
	}
	return nil
}

// putBack marks messages not yet tried as waiting for the next attempt.
func putBack(ctx context.Context, db DB, tenantID uuid.UUID, rest []automaticSend) error {
	if len(rest) == 0 {
		return nil
	}
	bg := context.WithoutCancel(ctx)
	return database.WithSystem(bg, db, tenantID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		for _, s := range rest {
			if err := q.FinishAutomaticSend(bg, messagingdb.FinishAutomaticSendParams{ID: s.id, Status: "retry"}); err != nil {
				return err
			}
		}
		return nil
	})
}

// personalise puts the person's first name where the text asks for it. With
// no first name, the field and the space before it go: "Hello
// {first_name}," becomes "Hello,". fields, by language, fill the switch's
// other fields.
func personalise(versions map[string]Content, firstName string, fields map[string]map[string]string) map[string]Content {
	firstName = strings.TrimSpace(firstName)
	out := make(map[string]Content, len(versions))
	for lang, c := range versions {
		fill := func(s string) string {
			if firstName == "" {
				s = strings.ReplaceAll(s, " "+FirstNameField, "")
			}
			s = strings.ReplaceAll(s, FirstNameField, firstName)
			for field, value := range fields[lang] {
				s = strings.ReplaceAll(s, field, value)
			}
			return s
		}
		out[lang] = Content{Subject: fill(c.Subject), Body: fill(c.Body)}
	}
	return out
}

// remindQuietCases emails whoever is assigned each case that went quiet,
// once for each time it does. The reminder says the case's number and
// links to it; it says nothing about the person or what the case is.
func (w *AutomaticDailyWorker) remindQuietCases(ctx context.Context, tenantID uuid.UUID, now time.Time) error {
	if w.QuietCases == nil {
		return nil
	}
	// First, which cases, and who may still be reminded.
	var quiet []QuietCase
	var tenantName, lang string
	err := database.WithSystem(ctx, w.DB, tenantID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetAutomaticMessage(ctx, string(AutomaticCaseQuiet))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || !row.Enabled {
			return err
		}
		if readOnly, err := tenants.ReadOnlyNow(ctx, tx, now); err != nil || readOnly {
			return err
		}
		if _, ok, err := sendingHours(ctx, tx, now); err != nil || !ok {
			return err
		}
		found, err := w.QuietCases(ctx, tx)
		if err != nil || len(found) == 0 {
			return err
		}
		if tenantName, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		if lang, err = tenants.LocaleOf(ctx, tx); err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(found))
		for _, c := range found {
			ids = append(ids, c.AssigneeID)
		}
		// Only members still working on cases are reminded.
		roles, err := tenants.ActiveRoles(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, c := range found {
			if role, ok := roles[c.AssigneeID]; ok && role.Can(tenants.CaseWrite) {
				quiet = append(quiet, c)
			}
		}
		return nil
	})
	if err != nil || len(quiet) == 0 {
		return wrap("finding quiet cases", err)
	}
	// Then each assignee's address, read as them.
	addresses := map[uuid.UUID]string{}
	for _, c := range quiet {
		if _, ok := addresses[c.AssigneeID]; ok {
			continue
		}
		to, err := memberEmail(ctx, w.DB, tenantID, c.AssigneeID)
		if err != nil {
			return wrap("reading a member's address", err)
		}
		addresses[c.AssigneeID] = to
	}
	// Then each reminder, recorded before it goes.
	type reminder struct {
		id, caseID uuid.UUID
		to         string
		number     int64
	}
	var toSend []reminder
	err = database.WithSystem(ctx, w.DB, tenantID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		for _, c := range quiet {
			to := addresses[c.AssigneeID]
			if to == "" {
				continue
			}
			id, err := q.StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(AutomaticCaseQuiet), Occasion: "case:" + c.ID.String() + ":" + strconv.FormatInt(c.QuietSince.Unix(), 10),
				UserID: uuid.NullUUID{UUID: c.AssigneeID, Valid: true}, Email: to, Language: lang,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // reminded already
			}
			if err != nil {
				return err
			}
			toSend = append(toSend, reminder{id: id, caseID: c.ID, to: to, number: c.Number})
		}
		return nil
	})
	if err != nil {
		return wrap("preparing case reminders", err)
	}
	for i, r := range toSend {
		providerID, sendErr := w.Mailer.Sender.Send(ctx, w.Mailer.caseReminder(tenantID, tenantName, lang, r.to, r.number, r.caseID, r.id))
		if err := finishSend(ctx, w.DB, tenantID, AutomaticCaseQuiet, r.id, providerID, sendErr); err != nil {
			rest := make([]automaticSend, 0, len(toSend)-i-1)
			for _, later := range toSend[i+1:] {
				rest = append(rest, automaticSend{id: later.id})
			}
			return errors.Join(err, putBack(ctx, w.DB, tenantID, rest))
		}
	}
	return nil
}

// memberEmail is a member's verified address, read as them in the tenant:
// that is how auth.People may be read. It is "" without one.
func memberEmail(ctx context.Context, db DB, tenantID, userID uuid.UUID) (string, error) {
	var to string
	err := database.WithTenant(ctx, db, tenantID, userID, func(tx pgx.Tx) error {
		people, err := auth.People(ctx, tx, []uuid.UUID{userID})
		if err != nil {
			return err
		}
		if p, ok := people[userID]; ok && p.Email != nil {
			to = *p.Email
		}
		return nil
	})
	return to, err
}

type reminderWords struct {
	subject, hello, quiet, button, why, sentFor string
}

var reminderText = map[string]reminderWords{
	"en": {
		subject: "Case #%s has been quiet for 14 days",
		hello:   "Hello,",
		quiet:   "Nothing has happened on case #%s, which is assigned to you, for 14 days.",
		button:  "Open the case",
		why:     "Writ sends this because the workspace turned on reminders about quiet cases.",
		sentFor: "Sent by Writ for %s.",
	},
	"fr": {
		subject: "Le dossier no %s est inactif depuis 14 jours",
		hello:   "Bonjour,",
		quiet:   "Il ne s’est rien passé depuis 14 jours dans le dossier no %s, qui vous est attribué.",
		button:  "Ouvrir le dossier",
		why:     "Writ envoie ce message parce que l’espace de travail a activé les rappels de dossiers inactifs.",
		sentFor: "Envoyé par Writ pour %s.",
	},
}

// caseReminder renders a reminder about a quiet case, in English and then
// French, each with a link to the case in the web app in that language.
func (m Mailer) caseReminder(tenantID uuid.UUID, tenantName, language, to string, number int64, caseID, sendID uuid.UUID) Email {
	n := strconv.FormatInt(number, 10)
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{language} {
		words := reminderText[lang]
		link := m.WebURL + "/" + lang + "/app/casework/" + caseID.String()
		quiet := sprintf(words.quiet, n)
		subjects = append(subjects, sprintf(words.subject, n))
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(words.hello + "\n\n" + quiet + "\n\n" + words.button + ": " + link + "\n\n" + words.why + "\n\n")
		text.WriteString("-- \n" + sprintf(words.sentFor, tenantName) + "\n")
		sections = append(sections, writSection{
			Lang: lang, Paragraphs: []string{words.hello, quiet}, Link: link, Button: words.button,
			After: words.why, SentFor: sprintf(words.sentFor, tenantName),
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": language, "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": tenantID.String(), "automatic": string(AutomaticCaseQuiet), "recipient": sendID.String()},
	}
}
