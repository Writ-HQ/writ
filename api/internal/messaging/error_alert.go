package messaging

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
)

// ErrorAlertArgs is the periodic job that emails platform administrators
// about errors that are new, or happened again after being resolved
// (decision 0080). One email lists them all, so a storm of errors is one
// email every ErrorAlertInterval at most, and each error is told once
// until it is resolved and comes back. Ignored errors are never told.
type ErrorAlertArgs struct{}

// Kind is the job's name.
func (ErrorAlertArgs) Kind() string { return "errtrack.alert" }

// ErrorAlertInterval is how often the alert job looks.
const ErrorAlertInterval = 15 * time.Minute

// errorAlertShown is how many errors one email lists; the rest are
// counted.
const errorAlertShown = 10

// ErrorAlertJob is the periodic job for the worker's client.
func ErrorAlertJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(ErrorAlertInterval), func() (river.JobArgs, *river.InsertOpts) {
		return ErrorAlertArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// ErrorAlertWorker sends the alerts.
type ErrorAlertWorker struct {
	river.WorkerDefaults[ErrorAlertArgs]
	DB     DB
	Mailer Mailer
}

// Work emails each platform administrator with an address. The errors are
// marked as told in the same transaction, which is rolled back when no
// email could be sent, so the next run tries again.
func (w *ErrorAlertWorker) Work(ctx context.Context, _ *river.Job[ErrorAlertArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	var admins []uuid.UUID
	err := pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		var err error
		admins, err = errtrack.AdminIDs(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("listing platform administrators", err)
	}
	var to []string
	for _, id := range admins {
		address, err := ownEmail(ctx, w.DB, id)
		if err != nil {
			return wrap("reading a platform administrator's address", err)
		}
		if address != "" {
			to = append(to, address)
		}
	}
	if len(to) == 0 {
		// Nobody to tell: the errors wait, unmarked, for someone.
		return nil
	}
	var sendErrs []error
	err = pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		alerts, err := errtrack.TakeAlerts(ctx, tx)
		if err != nil || len(alerts) == 0 {
			return err
		}
		sent := 0
		for _, address := range to {
			if _, err := w.Mailer.Sender.Send(ctx, w.Mailer.errorAlert(alerts, address)); err != nil {
				sendErrs = append(sendErrs, err)
				continue
			}
			sent++
		}
		if sent == 0 {
			return errors.Join(sendErrs...)
		}
		return nil
	})
	if err != nil {
		return wrap("sending error alerts", err)
	}
	// Some were told: the errors stay marked, and River's retry finds
	// none left to send. The failures are still reported.
	return errors.Join(sendErrs...)
}

// ownEmail is a user's verified address, read as that user.
func ownEmail(ctx context.Context, db DB, userID uuid.UUID) (string, error) {
	var to string
	err := database.WithUser(ctx, db, userID, func(tx pgx.Tx) error {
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

type errorAlertWords struct {
	subject, hello, intro, line, isNew, again, once, times, more, after, button, sentFor string
	services                                                                             map[string]string
}

var errorAlertText = map[string]errorAlertWords{
	"en": {
		subject: "Writ: errors to look at (%s)",
		hello:   "Hello,",
		intro:   "These errors are new in Writ, or happened again after being resolved:",
		line:    "%s: %s — %s — %s. %s",
		isNew:   "New",
		again:   "Back",
		once:    "once",
		times:   "%s times",
		more:    "And %s more.",
		after:   "Resolve or ignore each in the admin panel. A resolved error is told again if it comes back; an ignored one never is.",
		button:  "See the errors",
		sentFor: "Sent by Writ to its platform administrators.",
		services: map[string]string{
			errtrack.ServiceAPI: "API", errtrack.ServiceWorker: "background worker", errtrack.ServiceWeb: "web app",
		},
	},
	"fr": {
		subject: "Writ : erreurs à examiner (%s)",
		hello:   "Bonjour,",
		intro:   "Ces erreurs sont nouvelles dans Writ, ou se sont reproduites après avoir été résolues :",
		line:    "%s : %s — %s — %s. %s",
		isNew:   "Nouvelle",
		again:   "De retour",
		once:    "1 fois",
		times:   "%s fois",
		more:    "Et %s autres.",
		after:   "Résolvez ou ignorez chacune dans le panneau d’administration. Une erreur résolue est signalée de nouveau si elle revient ; une erreur ignorée ne l’est jamais.",
		button:  "Voir les erreurs",
		sentFor: "Envoyé par Writ à ses administrateurs de la plateforme.",
		services: map[string]string{
			errtrack.ServiceAPI: "API", errtrack.ServiceWorker: "programme des tâches en arrière-plan", errtrack.ServiceWeb: "application Web",
		},
	},
}

// errorAlert renders the alert, in English and then French. It holds what
// the admin panel shows of each error (its type, safe summary, program,
// route or job kind and count) and a link to it: never a message, a
// workspace or an account.
func (m Mailer) errorAlert(alerts []errtrack.Alert, to string) Email {
	count := strconv.Itoa(len(alerts))
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{"en", "fr"} {
		words := errorAlertText[lang]
		subjects = append(subjects, sprintf(words.subject, count))
		paragraphs := []string{words.hello, words.intro}
		for _, a := range alerts[:min(len(alerts), errorAlertShown)] {
			paragraphs = append(paragraphs, m.errorAlertLine(words, lang, a))
		}
		if n := len(alerts) - errorAlertShown; n > 0 {
			paragraphs = append(paragraphs, sprintf(words.more, strconv.Itoa(n)))
		}
		paragraphs = append(paragraphs, words.after)
		link := m.WebURL + "/" + lang + "/app/admin/errors"
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(strings.Join(paragraphs, "\n\n") + "\n\n" + words.button + ": " + link + "\n\n")
		text.WriteString("-- \n" + words.sentFor + "\n")
		sections = append(sections, writSection{Lang: lang, Paragraphs: paragraphs, Link: link, Button: words.button, SentFor: words.sentFor})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": "en", "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		// No workspace: the provider's reports on it are not applied.
		Tags: map[string]string{"alert": "errors"},
	}
}

func (m Mailer) errorAlertLine(words errorAlertWords, lang string, a errtrack.Alert) string {
	state := words.isNew
	if a.Reopened {
		state = words.again
	}
	name := a.Type
	if a.Summary != "" {
		name += " (" + a.Summary + ")"
	}
	where := words.services[a.Service]
	if w := cmp.Or(a.JobKind, a.Route); w != "" {
		where += ", " + w
	}
	often := words.once
	if a.Occurrences != 1 {
		often = sprintf(words.times, strconv.FormatInt(a.Occurrences, 10))
	}
	link := m.WebURL + "/" + lang + "/app/admin/errors/" + a.ID.String()
	return fmt.Sprintf(words.line, state, name, where, often, link)
}
