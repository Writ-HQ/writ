package messaging

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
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
	// Mailboxes sends from the inviter's own mailbox; nil sends every
	// invitation from Writ's address.
	Mailboxes OwnMailboxes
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
		accept:    "To accept, sign in with this email address. The invitation expires on %s.",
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
		accept:    "Pour accepter, connectez-vous avec cette adresse courriel. L’invitation expire le %s.",
		button:    "Accepter l’invitation",
		ignore:    "Si vous n’attendiez pas cette invitation, vous pouvez ignorer ce courriel. Personne ne se joint à l’équipe sans accepter.",
		sentFor:   "Envoyé par Writ pour %s.",
		roles: map[tenants.Role]string{
			tenants.RoleOwner: "Propriétaire", tenants.RoleAdmin: "Administrateur", tenants.RoleStaff: "Personnel",
			tenants.RoleVolunteer: "Bénévole",
		},
	},
}

// Work makes the invitation's link and emails it, at most once. An
// invitation accepted, revoked, replaced, expired, of a deleted tenant,
// already emailed, refused or tried, or from someone who may no longer
// invite to its role, is left alone (the last is revoked). If the
// provider says the message did not go, the attempt is released and the
// job is tried again with a new link; the one that did not go never
// works. If the provider took it but recording that fails, the job tried
// again sends nothing: a missing email is better than a second one.
func (w *InvitationWorker) Work(ctx context.Context, job *river.Job[tenants.InvitationEmailArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var inv tenants.InvitationEmail
	var found bool
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		inv, found, err = tenants.IssueInvitationEmail(ctx, tx, a.TenantID, a.InvitationID)
		return err
	})
	if err != nil {
		return wrap("preparing an invitation email", err)
	}
	if !found {
		return nil
	}
	email := w.Mailer.invitation(inv, a)
	// From the inviter's own mailbox when they have a working one; from
	// Writ's address otherwise, or once the mailbox has failed
	// ownMailboxTries times for a reason that may pass (decision 0086).
	sent, sendErr := false, error(nil)
	if w.Mailboxes != nil && inv.InviterID != uuid.Nil {
		sent, sendErr = w.Mailboxes.SendAs(ctx, a.TenantID, inv.InviterID, email)
		if sendErr != nil && job.JobRow != nil && job.Attempt >= ownMailboxTries {
			sent, sendErr = false, nil
		}
	}
	if !sent && sendErr == nil {
		_, sendErr = w.Mailer.Sender.Send(ctx, email)
	}
	// Recorded even if the job's own time is up: the attempt is over.
	bg := context.WithoutCancel(ctx)
	switch {
	case sendErr == nil:
		return wrap("recording an invitation email", database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
			return tenants.MarkInvitationEmailed(bg, tx, a.TenantID, a.InvitationID)
		}))
	case errors.Is(sendErr, ErrRejected):
		// The provider will never take it; the Team page shows it as
		// refused, and the inviter can ask for a link instead.
		return wrap("recording a refused invitation email", database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
			return tenants.MarkInvitationEmailRejected(bg, tx, a.TenantID, a.InvitationID)
		}))
	default:
		// The message did not go: let the job try again with a new link.
		releaseErr := database.WithSystem(bg, w.DB, a.TenantID, func(tx pgx.Tx) error {
			return tenants.ReleaseInvitationEmail(bg, tx, a.InvitationID)
		})
		return errors.Join(sendErr, wrap("releasing an invitation email", releaseErr))
	}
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
	var sections []writSection
	for i, lang := range order {
		words := invitationText[lang]
		role := words.roles[inv.Role]
		invited := sprintf(words.invited, inv.TenantName, role)
		if name := strings.TrimSpace(inv.InviterName); name != "" {
			invited = sprintf(words.invitedBy, name, inv.TenantName, role)
		}
		accept := sprintf(words.accept, expiryDate(lang, inv.ExpiresAt, inv.Location))
		link := m.WebURL + "/" + lang + "/invite#" + inv.Token
		subjects = append(subjects, sprintf(words.subject, inv.TenantName))
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		for _, p := range []string{words.hello, invited, accept} {
			text.WriteString(p + "\n\n")
		}
		text.WriteString(words.button + ": " + link + "\n\n" + words.ignore + "\n\n")
		text.WriteString("-- \n" + sprintf(words.sentFor, inv.TenantName) + "\n")
		sections = append(sections, writSection{
			Lang: lang, Paragraphs: []string{words.hello, invited, accept}, Link: link, Button: words.button,
			After: words.ignore, SentFor: sprintf(words.sentFor, inv.TenantName),
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": order[0], "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: inv.To, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": a.TenantID.String(), "invitation": a.InvitationID.String()},
	}
}

var (
	monthsEN = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	monthsFR = [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
)

// expiryDate is the day an invitation expires, in the tenant's time zone,
// written out in the language: "December 11, 2026", "11 décembre 2026"
// ("1er" for the first of a month, as French writes it).
func expiryDate(lang string, at time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	d := at.In(loc)
	if lang == "fr" {
		day := strconv.Itoa(d.Day())
		if d.Day() == 1 {
			day = "1er"
		}
		return day + " " + monthsFR[d.Month()-1] + " " + strconv.Itoa(d.Year())
	}
	return monthsEN[d.Month()-1] + " " + strconv.Itoa(d.Day()) + ", " + strconv.Itoa(d.Year())
}

// writSection is one language's part of an email Writ sends in its own
// name (invitations, reminders about quiet cases, trial notices), which
// writPage lays out one after the other. Its links are never tracked:
// some carry a secret.
type writSection struct {
	Lang       string
	Paragraphs []string
	Link       string
	Button     string
	After      string
	SentFor    string
}

var writPage = template.Must(template.New("writ").Parse(`<!doctype html>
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
{{- if $s.Button}}
<p style="margin:24px 0"><a ses:no-track href="{{$s.Link}}" style="display:inline-block;padding:12px 20px;background:#111111;color:#ffffff;text-decoration:none;border-radius:6px">{{$s.Button}}</a></p>{{end}}
<p style="margin:0 0 16px;color:#555555">{{$s.After}}</p>
<p style="margin:0;font-size:13px;color:#555555">{{$s.SentFor}}</p>
</div>
{{- end}}
</div>
</body>
</html>
`))
