package messaging

import (
	"context"
	"errors"

	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// WorkspaceInvitationWorker emails invitations to Writ (decision 0105),
// each at most once.
type WorkspaceInvitationWorker struct {
	river.WorkerDefaults[tenants.WorkspaceInvitationEmailArgs]
	DB     database.Beginner
	Mailer Mailer
}

// Work makes the invitation's link and emails it, unless it is no longer
// open. As InvitationWorker does, it lets the job try again only when the
// provider says the message did not go.
func (w *WorkspaceInvitationWorker) Work(ctx context.Context, job *river.Job[tenants.WorkspaceInvitationEmailArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	id := job.Args.InvitationID
	inv, found, err := tenants.IssueWorkspaceInvitationEmail(ctx, w.DB, id)
	if err != nil || !found {
		return err
	}
	sendErr := w.Mailer.SendWrit(ctx, workspaceInvitationNotice(inv))
	// Recorded even if the job's own time is up: the attempt is over.
	bg := context.WithoutCancel(ctx)
	switch {
	case sendErr == nil:
		return wrap("recording an invitation to Writ", tenants.MarkWorkspaceInvitationEmailed(bg, w.DB, id))
	case errors.Is(sendErr, ErrRejected):
		return wrap("recording a refused invitation to Writ", tenants.MarkWorkspaceInvitationRejected(bg, w.DB, id))
	default:
		return errors.Join(sendErr, wrap("releasing an invitation to Writ", tenants.ReleaseWorkspaceInvitationEmail(bg, w.DB, id)))
	}
}

func workspaceInvitationNotice(inv tenants.WorkspaceInvitationEmail) WritNotice {
	loc := tenants.Tenant{TimeZone: tenants.DefaultTimeZone}.Location()
	return WritNotice{
		To: inv.To, Language: inv.Language, Path: "/join#" + inv.Token,
		Words: map[string]WritWords{
			"en": {
				Subject: "Your invitation to Writ",
				Paragraphs: []string{
					"Hello,",
					"You are invited to use Writ, where your team keeps its contacts, casework and messages in one place.",
					"Create an account with this email address, then set up your own workspace. The invitation works until " + expiryDate("en", inv.ExpiresAt, loc) + ".",
				},
				Button: "Get started",
				After:  "If you were not expecting this invitation, you can ignore this email. No account is created unless you create one.",
			},
			"fr": {
				Subject: "Votre invitation à Writ",
				Paragraphs: []string{
					"Bonjour,",
					"Vous recevez une invitation à utiliser Writ, où votre équipe garde ses contacts, ses dossiers et ses messages au même endroit.",
					"Créez un compte avec cette adresse courriel, puis configurez votre propre espace de travail. L’invitation est valide jusqu’au " + expiryDate("fr", inv.ExpiresAt, loc) + ".",
				},
				Button: "Commencer",
				After:  "Si vous n’attendiez pas cette invitation, vous pouvez ignorer ce courriel. Aucun compte n’est créé à moins que vous n’en créiez un.",
			},
		},
	}
}
