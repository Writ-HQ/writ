package shifts

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
)

// LinkArgs is the job that sends the link to confirm a place asked for on
// a shift's page. It names the tenant and the request, and nothing else.
type LinkArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	SignupID uuid.UUID `json:"signup_id"`
}

// Kind is the job's name.
func (LinkArgs) Kind() string { return "shift.link" }

// InsertOpts tries for a few hours: the place is held for a day.
func (LinkArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// LinkWorker sends confirmation links.
type LinkWorker struct {
	river.WorkerDefaults[LinkArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

var errNoMailer = errors.New("shifts: this worker has no mail provider (MAIL_FROM)")

// Words of the confirmation email, in each language. Nothing the person
// typed is in it, not even their name, so a shift's page cannot be used
// to send someone else words of the sender's choosing.
var linkWords = map[string]struct{ subject, hello, asked, button, ignore string }{
	"en": {
		subject: "Confirm your place: {title}",
		hello:   "Hello,",
		asked:   "You asked {organisation} for a place on the volunteer shift “{title}”. We are holding it for you for 24 hours: to take it, use this link before then.",
		button:  "Confirm my place",
		ignore:  "If you did not ask for this, ignore this email. Nothing will be kept.",
	},
	"fr": {
		subject: "Confirmez votre place : {title}",
		hello:   "Bonjour,",
		asked:   "Vous avez demandé à {organisation} une place pour le quart de bénévolat « {title} ». Nous vous la gardons 24 heures : pour la prendre, utilisez ce lien d’ici là.",
		button:  "Confirmer ma place",
		ignore:  "Si vous n’avez rien demandé, ignorez ce courriel. Rien ne sera conservé.",
	},
}

// Work makes the request's token and sends the link, once. A request
// confirmed, run out or already sent to is left alone. If the provider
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
		q := shiftsdb.New(tx)
		place, err := q.GetAnySignupForUpdate(ctx, a.SignupID)
		if err != nil {
			return err
		}
		n, err := q.SetHoldToken(ctx, shiftsdb.SetHoldTokenParams{ID: place.ID, TokenHash: hash})
		if err != nil || n == 0 {
			return err
		}
		shift, err := q.GetAnyShift(ctx, place.ShiftID)
		if err != nil {
			return err
		}
		if settings, err = messaging.SettingsFor(ctx, tx); err != nil || settings == nil {
			return err
		}
		language := deref(place.Language)
		words := linkWords[language]
		fill := strings.NewReplacer("{organisation}", settings.FromName, "{title}", title(shift.TitleEn, shift.TitleFr, language))
		notice = messaging.Notice{
			To: deref(place.Email), Language: language,
			Subject:    fill.Replace(words.subject),
			Paragraphs: []string{words.hello, fill.Replace(words.asked)},
			Link:       w.Mailer.WebURL + "/" + language + "/volunteer/confirm?" + url.Values{"token": {token}}.Encode(),
			LinkText:   words.button,
			After:      []string{words.ignore},
			Tags:       map[string]string{"tenant": a.TenantID.String(), "shift_signup": place.ID.String()},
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
		return shiftsdb.New(tx).MarkHoldLinkSent(bg, a.SignupID)
	})
}
