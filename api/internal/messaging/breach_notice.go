package messaging

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// BreachNoticeArgs is the job that tells a workspace's owners that someone
// reported a possible breach (decision 0070). It carries ids only: the
// email says nothing about the breach.
type BreachNoticeArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	BreachID uuid.UUID `json:"breach_id"`
}

// Kind is the job's name.
func (BreachNoticeArgs) Kind() string { return "breach.reported_notice" }

// kindBreach is the automatic_sends kind of a breach notice: at most one
// per breach and owner.
const kindBreach AutomaticKind = "breach"

// BreachNoticeWorker emails each active owner, in English and French, with
// a link to the breach.
type BreachNoticeWorker struct {
	river.WorkerDefaults[BreachNoticeArgs]
	DB     DB
	Mailer Mailer
}

// Work sends the notice to each owner not yet told. It is sent in a
// read-only workspace too: a breach does not wait for billing.
func (w *BreachNoticeWorker) Work(ctx context.Context, job *river.Job[BreachNoticeArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var (
		owners []uuid.UUID
		name   string
		lang   string
	)
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		if lang, err = tenants.LocaleOf(ctx, tx); err != nil {
			return err
		}
		owners, err = tenants.ActiveOwners(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("reading a workspace's owners", err)
	}
	var errs []error
	for _, owner := range owners {
		to, err := memberEmail(ctx, w.DB, a.TenantID, owner)
		if err != nil {
			errs = append(errs, wrap("reading an owner's address", err))
			continue
		}
		if to == "" {
			continue
		}
		var id uuid.UUID
		err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
			var err error
			id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(kindBreach), Occasion: "breach:" + a.BreachID.String(),
				UserID: uuid.NullUUID{UUID: owner, Valid: true}, Email: to, Language: lang,
			})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // told already
		}
		if err != nil {
			errs = append(errs, wrap("recording a breach notice", err))
			continue
		}
		providerID, sendErr := w.Mailer.Sender.Send(ctx, w.Mailer.breachNotice(a, name, lang, to, id))
		if err := finishSend(ctx, w.DB, a.TenantID, kindBreach, id, providerID, sendErr); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type breachWords struct {
	subject, hello, body, after, button, sentFor string
}

var breachText = map[string]breachWords{
	"en": {
		subject: "A possible breach was reported in Writ",
		hello:   "Hello,",
		body:    "Someone on the team reported a possible breach of personal information in %s.",
		after:   "Open it in Writ to see what happened, who is affected and what to do next. Laws on privacy may require a report and a notice to the people affected as soon as possible, so please look at it soon.",
		button:  "Open the breach",
		sentFor: "Sent by Writ to the owners of %s.",
	},
	"fr": {
		subject: "Une atteinte possible a été signalée dans Writ",
		hello:   "Bonjour,",
		body:    "Une personne de l’équipe a signalé une atteinte possible aux renseignements personnels dans %s.",
		after:   "Ouvrez-la dans Writ pour voir ce qui s’est passé, qui est touché et quoi faire ensuite. Les lois sur la protection des renseignements personnels peuvent exiger une déclaration et un avis aux personnes touchées dès que possible : veuillez donc l’examiner rapidement.",
		button:  "Ouvrir l’atteinte",
		sentFor: "Envoyé par Writ aux propriétaires de %s.",
	},
}

// breachNotice renders a breach notice, in English and then French, each
// linking to the breach in the web app in that language. It names the
// workspace, never anything about the breach.
func (m Mailer) breachNotice(a BreachNoticeArgs, tenantName, language, to string, sendID uuid.UUID) Email {
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{language} {
		words := breachText[lang]
		link := m.WebURL + "/" + lang + "/app/settings/breaches/" + a.BreachID.String()
		body := sprintf(words.body, tenantName)
		sentFor := sprintf(words.sentFor, tenantName)
		subjects = append(subjects, words.subject)
		paragraphs := []string{words.hello, body, words.after}
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(strings.Join(paragraphs, "\n\n") + "\n\n" + words.button + ": " + link + "\n\n")
		text.WriteString("-- \n" + sentFor + "\n")
		sections = append(sections, writSection{Lang: lang, Paragraphs: paragraphs, Link: link, Button: words.button, SentFor: sentFor})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": language, "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": a.TenantID.String(), "automatic": string(kindBreach), "recipient": sendID.String()},
	}
}
