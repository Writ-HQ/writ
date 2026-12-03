package messaging

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file sends invitations to join a tenant's team (decision 0010):
// one email in English and French, from Writ on the tenant's behalf, with
// the link the person accepts through. The tenants module queues the job
// and makes the token; this module sends it.

// InvitationWorker emails invitations, each at most once.
type InvitationWorker struct {
	river.WorkerDefaults[tenants.InvitationEmailArgs]
	DB     database.Beginner
	Mailer Mailer
}

// invitationWords are an invitation email's words in each language. %s
// places are filled in order.
type invitationWords struct {
	subject, hello, invitedBy, invited, accept, button, ignore, sentFor string
	roles                                                               map[tenants.Role]string
}

var invitationText = map[string]invitationWords{
	"en": {
		subject:   "Join %s on Writ",
		hello:     "Hello,",
		invitedBy: "%s invited you to join the team of %s on Writ, with the role: %s.",
		invited:   "You are invited to join the team of %s on Writ, with the role: %s.",
		accept:    "To accept, sign in with this email address within 7 days.",
		button:    "Accept the invitation",
		ignore:    "If you were not expecting this invitation, you can ignore this email. Nobody joins the team without accepting.",
		sentFor:   "Sent by Writ for %s.",
		roles: map[tenants.Role]string{
			tenants.RoleOwner: "Owner", tenants.RoleAdmin: "Admin", tenants.RoleStaff: "Staff", tenants.RoleVolunteer: "Volunteer",
		},
	},
	"fr": {
		subject:   "Rejoignez %s sur Writ",
		hello:     "Bonjour,",
		invitedBy: "%s vous invite à rejoindre l’équipe de %s sur Writ, avec le rôle : %s.",
		invited:   "Vous recevez une invitation à rejoindre l’équipe de %s sur Writ, avec le rôle : %s.",
		accept:    "Pour accepter, connectez-vous avec cette adresse courriel d’ici 7 jours.",
		button:    "Accepter l’invitation",
		ignore:    "Si vous n’attendiez pas cette invitation, vous pouvez ignorer ce courriel. Personne ne se joint à l’équipe sans accepter.",
		sentFor:   "Envoyé par Writ pour %s.",
		roles: map[tenants.Role]string{
			tenants.RoleOwner: "Propriétaire", tenants.RoleAdmin: "Administrateur", tenants.RoleStaff: "Personnel",
			tenants.RoleVolunteer: "Bénévole",
		},
	},
}

// Work makes the invitation's link and emails it. An invitation accepted,
// revoked, replaced, expired or already emailed is left alone. If the
// provider fails in a way that may pass, the job is tried again with a new
// link; the one that did not go never works.
func (w *InvitationWorker) Work(ctx context.Context, job *river.Job[tenants.InvitationEmailArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var inv tenants.InvitationEmail
	var found bool
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		inv, found, err = tenants.IssueInvitationEmail(ctx, tx, a.InvitationID)
		return err
	})
	if err != nil {
		return wrap("preparing an invitation email", err)
	}
	if !found {
		return nil
	}
	if _, err := w.Mailer.Sender.Send(ctx, w.Mailer.invitation(inv, a)); err != nil {
		if errors.Is(err, ErrRejected) {
			// The provider will never take it; the team page shows it as
			// not sent, and the inviter can send a link instead.
			return nil
		}
		return err
	}
	// Recorded even if the job's own time is up: the message went.
	bg := context.WithoutCancel(ctx)
	return database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
		return tenants.MarkInvitationEmailed(bg, tx, a.InvitationID)
	})
}

// invitation renders an invitation email: the tenant's language first,
// then the other, each with its own link to the web app in that language.
func (m Mailer) invitation(inv tenants.InvitationEmail, a tenants.InvitationEmailArgs) Email {
	order := []string{"en", "fr"}
	if inv.Language == "fr" {
		order = []string{"fr", "en"}
	}
	var subjects []string
	var text strings.Builder
	var sections []invitationSection
	for i, lang := range order {
		words := invitationText[lang]
		role := words.roles[inv.Role]
		invited := sprintf(words.invited, inv.TenantName, role)
		if name := strings.TrimSpace(inv.InviterName); name != "" {
			invited = sprintf(words.invitedBy, name, inv.TenantName, role)
		}
		link := m.WebURL + "/" + lang + "/invite#" + inv.Token
		subjects = append(subjects, sprintf(words.subject, inv.TenantName))
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		for _, p := range []string{words.hello, invited, words.accept} {
			text.WriteString(p + "\n\n")
		}
		text.WriteString(words.button + ": " + link + "\n\n" + words.ignore + "\n\n")
		text.WriteString("-- \n" + sprintf(words.sentFor, inv.TenantName) + "\n")
		sections = append(sections, invitationSection{
			Lang: lang, Paragraphs: []string{words.hello, invited, words.accept}, Link: link, Button: words.button,
			After: words.ignore, SentFor: sprintf(words.sentFor, inv.TenantName),
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = invitationPage.Execute(&html, map[string]any{"Lang": order[0], "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: inv.To, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": a.TenantID.String(), "invitation": a.InvitationID.String()},
	}
}

type invitationSection struct {
	Lang       string
	Paragraphs []string
	Link       string
	Button     string
	After      string
	SentFor    string
}

var invitationPage = template.Must(template.New("invitation").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Subject}}</title></head>
<body style="margin:0;padding:24px;background:#ffffff;color:#111111;font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5">
<div style="max-width:600px;margin:0 auto">
{{- range $i, $s := .Sections}}
{{- if $i}}
<hr style="border:none;border-top:1px solid #dddddd;margin:32px 0">{{end}}
<div lang="{{$s.Lang}}">
{{- range $s.Paragraphs}}
<p style="margin:0 0 16px">{{.}}</p>{{end}}
<p style="margin:24px 0"><a href="{{$s.Link}}" style="display:inline-block;padding:12px 20px;background:#111111;color:#ffffff;text-decoration:none;border-radius:6px">{{$s.Button}}</a></p>
<p style="margin:0 0 16px;color:#555555">{{$s.After}}</p>
<p style="margin:0;font-size:13px;color:#555555">{{$s.SentFor}}</p>
</div>
{{- end}}
</div>
</body>
</html>
`))
