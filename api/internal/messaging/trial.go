package messaging

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// TrialScanArgs is the periodic job that tells the owners of workspaces on
// a trial when it is about to end and when it has (decision 0064). It runs
// every hour. Each notice is an automatic send of kind trial: it goes to
// each owner at most once for a trial end, and one the provider could not
// take goes at the next run.
type TrialScanArgs struct{}

// Kind is the job's name.
func (TrialScanArgs) Kind() string { return "trial.scan" }

// TrialScanJob is the periodic job for the worker's client.
func TrialScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return TrialScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// kindTrial is the automatic_sends kind of a trial notice. It is not a
// switch a workspace turns on (AutomaticKinds): every trial gets them.
const kindTrial AutomaticKind = "trial"

// TrialScanWorker sends the trial notices that are due.
type TrialScanWorker struct {
	river.WorkerDefaults[TrialScanArgs]
	DB     DB
	Mailer Mailer
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Work finds the trials with a notice due and emails each owner.
func (w *TrialScanWorker) Work(ctx context.Context, _ *river.Job[TrialScanArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	var trials []tenants.Trial
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		trials, err = tenants.OnTrial(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("finding trials", err)
	}
	var errs []error
	for _, t := range trials {
		notice, ok := tenants.DueNotice(t.EndsAt, now)
		if !ok {
			continue
		}
		if err := w.notify(ctx, t, notice); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// notify emails the notice to each of the tenant's owners who has not had
// it for this trial end, recording each before it goes.
func (w *TrialScanWorker) notify(ctx context.Context, t tenants.Trial, notice tenants.TrialNotice) error {
	var (
		owners []uuid.UUID
		name   string
		lang   string
		loc    *time.Location
	)
	err := database.WithSystem(ctx, w.DB, t.TenantID, func(tx pgx.Tx) error {
		var err error
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		if lang, err = tenants.LocaleOf(ctx, tx); err != nil {
			return err
		}
		if loc, err = tenants.LocationOf(ctx, tx); err != nil {
			return err
		}
		owners, err = tenants.ActiveOwners(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("reading a trial's owners", err)
	}
	occasion := "trial:" + string(notice) + ":" + strconv.FormatInt(t.EndsAt.Unix(), 10)
	var errs []error
	for _, owner := range owners {
		to, err := memberEmail(ctx, w.DB, t.TenantID, owner)
		if err != nil {
			errs = append(errs, wrap("reading an owner's address", err))
			continue
		}
		if to == "" {
			continue
		}
		var id uuid.UUID
		err = database.WithSystem(ctx, w.DB, t.TenantID, func(tx pgx.Tx) error {
			var err error
			id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(kindTrial), Occasion: occasion,
				UserID: uuid.NullUUID{UUID: owner, Valid: true}, Email: to, Language: lang,
			})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // told already
		}
		if err != nil {
			errs = append(errs, wrap("recording a trial notice", err))
			continue
		}
		providerID, sendErr := w.Mailer.Sender.Send(ctx, w.Mailer.trialNotice(t, notice, name, lang, loc, to, id))
		if err := finishSend(ctx, w.DB, t.TenantID, kindTrial, id, providerID, sendErr); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type trialWords struct {
	subject, hello, body, after, button, sentFor string
}

// trialText is what each notice says. The two before the end differ only
// in their subject.
var trialText = func() map[tenants.TrialNotice]map[string]trialWords {
	endsEN, endsFR := "The free trial of %s ends on %s.", "L’essai gratuit de %s se termine le %s."
	return map[tenants.TrialNotice]map[string]trialWords{
		tenants.NoticeDays7: {
			"en": {subject: "Your Writ trial ends in 7 days", body: endsEN},
			"fr": {subject: "Votre essai de Writ se termine dans 7 jours", body: endsFR},
		},
		tenants.NoticeDays2: {
			"en": {subject: "Your Writ trial ends in 2 days", body: endsEN},
			"fr": {subject: "Votre essai de Writ se termine dans 2 jours", body: endsFR},
		},
		tenants.NoticeEnded: {
			"en": {subject: "Your Writ trial has ended", body: "The free trial of %s ended on %s. The workspace is now read-only."},
			"fr": {subject: "Votre essai de Writ est terminé", body: "L’essai gratuit de %s s’est terminé le %s. L’espace de travail est maintenant en lecture seule."},
		},
	}
}()

// trialCommon are the words every trial notice shares.
var trialCommon = map[string]trialWords{
	"en": {
		hello:   "Hello,",
		after:   "Once a trial ends, your team can still read and export everything in the workspace, but cannot add or change anything, and Writ sends no mailings, posts or automatic messages for it. Public signup pages and unsubscribe links keep working. To keep using it, choose a plan in the workspace’s Settings, under Billing.",
		button:  "Choose a plan",
		sentFor: "Sent by Writ to the owners of %s.",
	},
	"fr": {
		hello:   "Bonjour,",
		after:   "Une fois l’essai terminé, votre équipe peut encore consulter et exporter tout le contenu de l’espace de travail, mais ne peut rien ajouter ni modifier, et Writ ne fait plus d’envois, de publications ni de messages automatiques en son nom. Les pages d’inscription publiques et les liens de désabonnement restent en service. Pour continuer à l’utiliser, choisissez un forfait dans les paramètres de l’espace de travail, sous Facturation.",
		button:  "Choisir un forfait",
		sentFor: "Envoyé par Writ aux propriétaires de %s.",
	},
}

// trialNotice renders a trial notice, in English and then French, each
// with a link to Settings → Billing in the web app, in that language,
// where an owner subscribes (decision 0065).
func (m Mailer) trialNotice(t tenants.Trial, notice tenants.TrialNotice, tenantName, language string, loc *time.Location, to string, sendID uuid.UUID) Email {
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{language} {
		words, common := trialText[notice][lang], trialCommon[lang]
		link := m.WebURL + "/" + lang + "/app/settings/billing"
		body := sprintf(words.body, tenantName, expiryDate(lang, t.EndsAt, loc))
		sentFor := sprintf(common.sentFor, tenantName)
		subjects = append(subjects, words.subject)
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(common.hello + "\n\n" + body + "\n\n" + common.after + "\n\n" + common.button + ": " + link + "\n\n")
		text.WriteString("-- \n" + sentFor + "\n")
		sections = append(sections, writSection{
			Lang: lang, Paragraphs: []string{common.hello, body, common.after}, Link: link, Button: common.button,
			SentFor: sentFor,
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": language, "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": t.TenantID.String(), "automatic": string(kindTrial), "recipient": sendID.String()},
	}
}
