package petitions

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
	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
)

// LinkArgs is the job that sends the link to confirm a signature made on
// a petition's page. It names the tenant and the signature, and nothing
// else.
type LinkArgs struct {
	TenantID    uuid.UUID `json:"tenant_id"`
	SignatureID uuid.UUID `json:"signature_id"`
}

// Kind is the job's name.
func (LinkArgs) Kind() string { return "petition.link" }

// InsertOpts tries for a few hours: the signature waits a week.
func (LinkArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// LinkWorker sends confirmation links.
type LinkWorker struct {
	river.WorkerDefaults[LinkArgs]
	DB     database.Beginner
	Mailer messaging.Mailer
}

var errNoMailer = errors.New("petitions: this worker has no mail provider (MAIL_FROM)")

// Words of the confirmation email, in each language. Nothing the person
// typed is in it, not even their name, so a petition's page cannot be
// used to send someone else words of the sender's choosing.
var linkWords = map[string]struct{ subject, hello, asked, button, ignore string }{
	"en": {
		subject: "Confirm your signature: {title}",
		hello:   "Hello,",
		asked:   "You signed the petition “{title}” from {organisation}. Your signature counts once you confirm it with this link, within 7 days.",
		button:  "Confirm my signature",
		ignore:  "If you did not sign it, ignore this email. Nothing will be kept.",
	},
	"fr": {
		subject: "Confirmez votre signature : {title}",
		hello:   "Bonjour,",
		asked:   "Vous avez signé la pétition « {title} » de {organisation}. Votre signature compte une fois confirmée avec ce lien, d’ici 7 jours.",
		button:  "Confirmer ma signature",
		ignore:  "Si vous ne l’avez pas signée, ignorez ce courriel. Rien ne sera conservé.",
	},
}

// Work makes the signature's token and sends the link, once. A signature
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
		q := petitionsdb.New(tx)
		sig, err := q.GetAnySignatureForUpdate(ctx, a.SignatureID)
		if err != nil {
			return err
		}
		n, err := q.SetPendingToken(ctx, petitionsdb.SetPendingTokenParams{ID: sig.ID, TokenHash: hash})
		if err != nil || n == 0 {
			return err
		}
		petition, err := q.GetAnyPetition(ctx, sig.PetitionID)
		if err != nil {
			return err
		}
		if settings, err = messaging.SettingsFor(ctx, tx); err != nil || settings == nil {
			return err
		}
		words := linkWords[sig.Language]
		fill := strings.NewReplacer("{organisation}", settings.FromName, "{title}", title(petition.TitleEn, petition.TitleFr, sig.Language))
		notice = messaging.Notice{
			To: deref(sig.Email), Language: sig.Language,
			Subject:    fill.Replace(words.subject),
			Paragraphs: []string{words.hello, fill.Replace(words.asked)},
			Link:       w.Mailer.WebURL + "/" + sig.Language + "/petitions/confirm?" + url.Values{"token": {token}}.Encode(),
			LinkText:   words.button,
			After:      []string{words.ignore},
			Tags:       map[string]string{"tenant": a.TenantID.String(), "petition_signature": sig.ID.String()},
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
		return petitionsdb.New(tx).MarkLinkSent(bg, a.SignatureID)
	})
}
