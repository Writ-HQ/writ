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

// SuspensionNoticeArgs is the job that tells a workspace's owners that a
// platform administrator suspended it, or lifted its suspension (decision
// 0077). Change is a fresh id for each change, so each is told once. The
// email never gives the reason.
type SuspensionNoticeArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	Change    uuid.UUID `json:"change"`
	Suspended bool      `json:"suspended"`
}

// Kind is the job's name.
func (SuspensionNoticeArgs) Kind() string { return "workspace.suspension_notice" }

// kindSuspension is the automatic_sends kind of a suspension notice: at
// most one per change and owner.
const kindSuspension AutomaticKind = "suspension"

// SuspensionNoticeWorker emails each active owner, in English and French.
type SuspensionNoticeWorker struct {
	river.WorkerDefaults[SuspensionNoticeArgs]
	DB     DB
	Mailer Mailer
}

// Work sends the notice to each owner not yet told. A suspended workspace
// is read-only, and this is sent all the same: it is Writ writing to the
// owners, not the workspace writing to anyone.
func (w *SuspensionNoticeWorker) Work(ctx context.Context, job *river.Job[SuspensionNoticeArgs]) error {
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
				Kind: string(kindSuspension), Occasion: "suspension:" + a.Change.String(),
				UserID: uuid.NullUUID{UUID: owner, Valid: true}, Email: to, Language: lang,
			})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // told already
		}
		if err != nil {
			errs = append(errs, wrap("recording a suspension notice", err))
			continue
		}
		providerID, sendErr := w.Mailer.Sender.Send(ctx, w.Mailer.suspensionNotice(a, name, lang, to, id))
		if err := finishSend(ctx, w.DB, a.TenantID, kindSuspension, id, providerID, sendErr); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type suspensionWords struct {
	subject, hello, body, after, button, sentFor string
}

var suspensionText = map[bool]map[string]suspensionWords{
	true: {
		"en": {
			subject: "Writ has suspended your workspace",
			hello:   "Hello,",
			body:    "Writ has suspended %s. Your team can still sign in, read its information and export it, but nothing in it can be changed, and Writ sends nothing for it: no mailings, posts or automatic messages.",
			after:   "If you have questions, or think this is a mistake, please write to Writ through the contact page.",
			button:  "Open Writ",
			sentFor: "Sent by Writ to the owners of %s.",
		},
		"fr": {
			subject: "Writ a suspendu votre espace de travail",
			hello:   "Bonjour,",
			body:    "Writ a suspendu %s. Votre équipe peut toujours se connecter, consulter ses renseignements et les exporter, mais rien ne peut y être modifié, et Writ n’envoie rien en son nom : ni envois, ni publications, ni messages automatiques.",
			after:   "Si vous avez des questions ou pensez qu’il s’agit d’une erreur, veuillez écrire à Writ depuis la page de contact.",
			button:  "Ouvrir Writ",
			sentFor: "Envoyé par Writ aux propriétaires de %s.",
		},
	},
	false: {
		"en": {
			subject: "Your workspace works again",
			hello:   "Hello,",
			body:    "Writ has lifted the suspension of %s. Your team can change its information again, and Writ sends its mailings, posts and automatic messages as before.",
			after:   "Mailings and posts scheduled while it was suspended were not sent: please check them.",
			button:  "Open Writ",
			sentFor: "Sent by Writ to the owners of %s.",
		},
		"fr": {
			subject: "Votre espace de travail fonctionne de nouveau",
			hello:   "Bonjour,",
			body:    "Writ a levé la suspension de %s. Votre équipe peut de nouveau modifier ses renseignements, et Writ envoie ses envois, publications et messages automatiques comme avant.",
			after:   "Les envois et publications prévus pendant la suspension n’ont pas été envoyés : veuillez les vérifier.",
			button:  "Ouvrir Writ",
			sentFor: "Envoyé par Writ aux propriétaires de %s.",
		},
	},
}

// suspensionNotice renders a suspension notice, in English and then
// French, each linking to the web app in that language. It names the
// workspace and never says why.
func (m Mailer) suspensionNotice(a SuspensionNoticeArgs, tenantName, language, to string, sendID uuid.UUID) Email {
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{language} {
		words := suspensionText[a.Suspended][lang]
		link := m.WebURL + "/" + lang + "/app"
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
		Tags: map[string]string{"tenant": a.TenantID.String(), "automatic": string(kindSuspension), "recipient": sendID.String()},
	}
}
