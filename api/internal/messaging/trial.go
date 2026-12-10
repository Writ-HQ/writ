package messaging

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// TrialScanArgs is the periodic job that tells the owners of workspaces on
// a trial when it is about to end and when it has (decision 0064). It runs
// every hour; each notice goes at most once for a trial.
type TrialScanArgs struct{}

// Kind is the job's name.
func (TrialScanArgs) Kind() string { return "trial.scan" }

// TrialScanJob is the periodic job for the worker's client.
func TrialScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return TrialScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// TrialScanWorker sends the trial notices that are due.
type TrialScanWorker struct {
	river.WorkerDefaults[TrialScanArgs]
	DB     DB
	Mailer Mailer
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Work finds the trials with a notice due and emails each owner. A notice
// is recorded before it goes, so a failure to send loses it rather than
// sending it twice.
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

func (w *TrialScanWorker) notify(ctx context.Context, t tenants.Trial, notice tenants.TrialNotice) error {
	var (
		owners []uuid.UUID
		name   string
		loc    *time.Location
		fresh  bool
	)
	err := database.WithSystem(ctx, w.DB, t.TenantID, func(tx pgx.Tx) error {
		var err error
		if fresh, err = tenants.RecordTrialNotice(ctx, tx, notice, t.EndsAt); err != nil || !fresh {
			return err
		}
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		if loc, err = tenants.LocationOf(ctx, tx); err != nil {
			return err
		}
		owners, err = tenants.ActiveOwners(ctx, tx)
		return err
	})
	if err != nil || !fresh {
		return wrap("recording a trial notice", err)
	}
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
		if _, err := w.Mailer.Sender.Send(ctx, w.Mailer.trialNotice(t, notice, name, loc, to)); err != nil {
			errs = append(errs, wrap("sending a trial notice", err))
		}
	}
	return errors.Join(errs...)
}

type trialWords struct {
	subject, hello, body, after, button, sentFor string
}

var trialText = map[tenants.TrialNotice]map[string]trialWords{
	tenants.NoticeDays7: {
		"en": {
			subject: "Your Writ trial ends in 7 days",
			body:    "The free trial of %s ends on %s.",
		},
		"fr": {
			subject: "Votre essai de Writ se termine dans 7 jours",
			body:    "L’essai gratuit de %s se termine le %s.",
		},
	},
	tenants.NoticeDays2: {
		"en": {
			subject: "Your Writ trial ends in 2 days",
			body:    "The free trial of %s ends on %s.",
		},
		"fr": {
			subject: "Votre essai de Writ se termine dans 2 jours",
			body:    "L’essai gratuit de %s se termine le %s.",
		},
	},
	tenants.NoticeEnded: {
		"en": {
			subject: "Your Writ trial has ended",
			body:    "The free trial of %s ended on %s. The workspace is now read-only.",
		},
		"fr": {
			subject: "Votre essai de Writ est terminé",
			body:    "L’essai gratuit de %s s’est terminé le %s. L’espace de travail est maintenant en lecture seule.",
		},
	},
}

// trialCommon are the words every trial notice shares.
var trialCommon = map[string]trialWords{
	"en": {
		hello:   "Hello,",
		after:   "Once a trial ends, your team can still read and export everything in the workspace, but cannot add or change anything, and Writ sends nothing for it. To keep using Writ, write to us.",
		button:  "Contact us",
		sentFor: "Sent by Writ to the owners of %s.",
	},
	"fr": {
		hello:   "Bonjour,",
		after:   "Une fois l’essai terminé, votre équipe peut encore consulter et exporter tout le contenu de l’espace de travail, mais ne peut rien ajouter ni modifier, et Writ n’envoie plus rien en son nom. Pour continuer à utiliser Writ, écrivez-nous.",
		button:  "Nous écrire",
		sentFor: "Envoyé par Writ aux propriétaires de %s.",
	},
}

// trialNotice renders a trial notice, in English and then French, each
// with a link to Writ's contact page in that language. Billing in the web
// app replaces the link (issue #130).
func (m Mailer) trialNotice(t tenants.Trial, notice tenants.TrialNotice, tenantName string, loc *time.Location, to string) Email {
	var subjects []string
	var text strings.Builder
	var sections []invitationSection
	for i, lang := range []string{"en", "fr"} {
		words, common := trialText[notice][lang], trialCommon[lang]
		link := m.WebURL + "/" + lang + "/contact"
		body := sprintf(words.body, tenantName, expiryDate(lang, t.EndsAt, loc))
		sentFor := sprintf(common.sentFor, tenantName)
		subjects = append(subjects, words.subject)
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(common.hello + "\n\n" + body + "\n\n" + common.after + "\n\n" + common.button + ": " + link + "\n\n")
		text.WriteString("-- \n" + sentFor + "\n")
		sections = append(sections, invitationSection{
			Lang: lang, Paragraphs: []string{common.hello, body, common.after}, Link: link, Button: common.button,
			SentFor: sentFor,
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = invitationPage.Execute(&html, map[string]any{"Lang": "en", "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": t.TenantID.String(), "trial_notice": string(notice)},
	}
}
