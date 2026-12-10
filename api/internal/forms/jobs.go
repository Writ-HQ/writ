package forms

import (
	"context"
	"errors"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// LinkArgs is the job that sends the link to confirm a request. It names
// the tenant and the request, and nothing else.
type LinkArgs struct {
	TenantID     uuid.UUID `json:"tenant_id"`
	SubmissionID uuid.UUID `json:"submission_id"`
}

// Kind is the job's name.
func (LinkArgs) Kind() string { return "signup.link" }

// InsertOpts tries for about a day: a link sent later than that is of
// little use.
func (LinkArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// LinkWorker sends confirmation links.
type LinkWorker struct {
	river.WorkerDefaults[LinkArgs]
	DB     DB
	Mailer messaging.Mailer
}

// Words of the confirmation email, in each language. Nothing the person
// typed is in it, not even their name, so a form cannot be used to send
// someone else words of the sender's choosing.
var linkWords = map[string]struct{ subject, hello, asked, button, ignore string }{
	"en": {
		subject: "Confirm your subscription: %s",
		hello:   "Hello,",
		asked:   "You asked to get email from %s through the form “%s”. To confirm, use this link within 7 days.",
		button:  "Confirm my subscription",
		ignore:  "If you did not ask for this, ignore this email. Your address will not be added.",
	},
	"fr": {
		subject: "Confirmez votre abonnement : %s",
		hello:   "Bonjour,",
		asked:   "Vous avez demandé à recevoir les courriels de %s au moyen du formulaire « %s ». Pour confirmer, utilisez ce lien d’ici 7 jours.",
		button:  "Confirmer mon abonnement",
		ignore:  "Si vous n’avez rien demandé, ignorez ce courriel. Votre adresse ne sera pas ajoutée.",
	},
}

// Work makes the request's token and sends the link, once. A request
// confirmed, expired or already sent to is left alone. If the provider
// fails in a way that may pass, the job is tried again with a new token.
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
		q := formsdb.New(tx)
		sub, err := q.GetSubmissionForUpdate(ctx, a.SubmissionID)
		if err != nil {
			return err
		}
		n, err := q.SetToken(ctx, formsdb.SetTokenParams{ID: sub.ID, TokenHash: hash})
		if err != nil || n == 0 {
			return err
		}
		form, err := q.GetAnyForm(ctx, sub.FormID)
		if err != nil {
			return err
		}
		if settings, err = messaging.SettingsFor(ctx, tx); err != nil || settings == nil {
			return err
		}
		words := linkWords[sub.Language]
		title := form.TitleEn
		if sub.Language == "fr" {
			title = form.TitleFr
		}
		notice = messaging.Notice{
			To: deref(sub.Email), Language: sub.Language,
			Subject:    fill(words.subject, settings.FromName),
			Paragraphs: []string{words.hello, fill(words.asked, settings.FromName, title)},
			Link:       w.Mailer.WebURL + "/" + sub.Language + "/forms/confirm?" + url.Values{"token": {token}}.Encode(),
			LinkText:   words.button,
			After:      []string{words.ignore},
			Tags:       map[string]string{"tenant": a.TenantID.String(), "signup": sub.ID.String()},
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
	// Recorded even if the job's own time is up: the message went.
	bg := context.WithoutCancel(ctx)
	return database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
		return formsdb.New(tx).MarkLinkSent(bg, a.SubmissionID)
	})
}

// fill puts values into the %s places of format, in order, in one pass.
func fill(format string, values ...string) string {
	out := make([]byte, 0, len(format))
	for i := 0; i < len(format); i++ {
		if i+1 < len(format) && format[i] == '%' && format[i+1] == 's' && len(values) > 0 {
			out = append(out, values[0]...)
			values = values[1:]
			i++
			continue
		}
		out = append(out, format[i])
	}
	return string(out)
}
