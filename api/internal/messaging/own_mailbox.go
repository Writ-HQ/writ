package messaging

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// OwnMailboxes sends email from a team member's own mailbox (decision
// 0086). Package mailboxes implements it; this module only calls it.
type OwnMailboxes interface {
	// SendAs sends e from userID's own mailbox in tenantID, as that
	// mailbox's address and name. sent is false, with no error, when the
	// message should go from Writ's address instead: the person has no
	// working mailbox, it has sent its 200 for the day, the workspace is
	// read-only, or the provider refused the password just now. An error
	// is a failure that may pass, such as the server being unreachable.
	SendAs(ctx context.Context, tenantID, userID uuid.UUID, e Email) (sent bool, err error)
}

// ownMailboxTries is how many times an invitation is tried from the
// inviter's mailbox when it fails for a reason that may pass. After that
// it goes from Writ's address, so the invitation still arrives.
const ownMailboxTries = 3

// MailboxNoticeArgs is the job that tells a person their mailbox needs
// connecting again (decision 0086). It carries ids only.
type MailboxNoticeArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	UserID    uuid.UUID `json:"user_id"`
	MailboxID uuid.UUID `json:"mailbox_id"`
}

// Kind is the job's name.
func (MailboxNoticeArgs) Kind() string { return "mailbox.reconnect_notice" }

// kindMailbox is the automatic_sends kind of the notice: at most once per
// mailbox (connecting again makes a new one).
const kindMailbox AutomaticKind = "mailbox"

// MailboxNoticeWorker emails the notice from Writ, in English and French,
// with a link to the page where the mailbox is connected again.
type MailboxNoticeWorker struct {
	river.WorkerDefaults[MailboxNoticeArgs]
	DB     DB
	Mailer Mailer
}

var mailboxText = map[string]WritWords{
	"en": {
		Subject: "Connect your mailbox to Writ again",
		Paragraphs: []string{
			"Hello,",
			"Your email provider refused the password Writ uses to send from your mailbox in %s. It may have been changed, or an app password may have been removed.",
			"Until you connect it again, invitations you send go from Writ's address instead.",
		},
		Button: "Connect it again",
	},
	"fr": {
		Subject: "Connectez de nouveau votre boîte courriel à Writ",
		Paragraphs: []string{
			"Bonjour,",
			"Votre fournisseur de courriel a refusé le mot de passe que Writ utilise pour envoyer depuis votre boîte dans %s. Il a peut-être été changé, ou un mot de passe d’application a peut-être été supprimé.",
			"D’ici à ce que vous la connectiez de nouveau, les invitations que vous envoyez partent de l’adresse de Writ.",
		},
		Button: "La connecter de nouveau",
	},
}

// Work sends the notice once. The person may have left since; then they
// are not told.
func (w *MailboxNoticeWorker) Work(ctx context.Context, job *river.Job[MailboxNoticeArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	to, err := memberEmail(ctx, w.DB, a.TenantID, a.UserID)
	if err != nil {
		return wrap("reading a member's address", err)
	}
	if to == "" {
		return nil
	}
	var name, lang string
	if err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		lang, err = tenants.LocaleOf(ctx, tx)
		return err
	}); err != nil {
		return wrap("reading a workspace's name", err)
	}
	var id uuid.UUID
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
			Kind: string(kindMailbox), Occasion: "mailbox:" + a.MailboxID.String(),
			UserID: uuid.NullUUID{UUID: a.UserID, Valid: true}, Email: to, Language: lang,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // told already
	}
	if err != nil {
		return wrap("recording a mailbox notice", err)
	}
	words := map[string]WritWords{}
	for lang, ww := range mailboxText {
		ps := append([]string(nil), ww.Paragraphs...)
		ps[1] = sprintf(ps[1], name)
		ww.Paragraphs = ps
		words[lang] = ww
	}
	e := w.Mailer.writNotice(WritNotice{To: to, Language: lang, Words: words, Path: "/app/settings/email"})
	e.Tags = map[string]string{"tenant": a.TenantID.String(), "automatic": string(kindMailbox), "recipient": id.String()}
	providerID, sendErr := w.Mailer.Sender.Send(ctx, e)
	return finishSend(ctx, w.DB, a.TenantID, kindMailbox, id, providerID, sendErr)
}
