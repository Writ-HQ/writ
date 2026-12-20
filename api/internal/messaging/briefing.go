package messaging

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The weekly briefing (decision 0097): written by the assist module,
// approved by an owner or admin, and emailed here to the workspace's
// owners, once each.

const kindBriefing AutomaticKind = "briefing"

// Briefing is an approved weekly briefing, ready to send. Paragraphs are
// counts and summaries the team has read before approving; they may hold
// what the team wrote, so they are personal data: never log them.
type Briefing struct {
	TenantID uuid.UUID
	// ID is the briefing's suggestion: each owner gets it once.
	ID         uuid.UUID
	Language   string
	Subject    string
	Paragraphs []string
}

// SendBriefing emails an approved briefing to each owner of the workspace
// not yet sent it. A read-only workspace sends nothing.
func (m Mailer) SendBriefing(ctx context.Context, db DB, b Briefing) error {
	if m.Sender == nil {
		return errNoMailer
	}
	var (
		owners   []uuid.UUID
		name     string
		readOnly bool
	)
	err := database.WithSystem(ctx, db, b.TenantID, func(tx pgx.Tx) error {
		var err error
		if readOnly, err = tenants.ReadOnlyNow(ctx, tx, time.Now()); err != nil || readOnly {
			return err
		}
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		owners, err = tenants.ActiveOwners(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("reading a workspace's owners", err)
	}
	if readOnly {
		return nil
	}
	var errs []error
	for _, owner := range owners {
		to, err := memberEmail(ctx, db, b.TenantID, owner)
		if err != nil {
			errs = append(errs, wrap("reading an owner's address", err))
			continue
		}
		if to == "" {
			continue
		}
		var id uuid.UUID
		err = database.WithSystem(ctx, db, b.TenantID, func(tx pgx.Tx) error {
			var err error
			id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(kindBriefing), Occasion: "briefing:" + b.ID.String(),
				UserID: uuid.NullUUID{UUID: owner, Valid: true}, Email: to, Language: b.Language,
			})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // sent already
		}
		if err != nil {
			errs = append(errs, wrap("recording a briefing", err))
			continue
		}
		providerID, sendErr := m.Sender.Send(ctx, m.briefing(b, name, to, id))
		if err := finishSend(ctx, db, b.TenantID, kindBriefing, id, providerID, sendErr); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type briefingWords struct {
	button, sentFor string
}

var briefingText = map[string]briefingWords{
	"en": {button: "Open Writ", sentFor: "Sent by Writ to the owners of %s. Someone on the team read it before it was sent."},
	"fr": {button: "Ouvrir Writ", sentFor: "Envoyé par Writ aux propriétaires de %s. Une personne de l’équipe l’a lu avant l’envoi."},
}

// briefing renders a briefing in its one language, linking to Writ.
func (m Mailer) briefing(b Briefing, tenantName, to string, sendID uuid.UUID) Email {
	lang := b.Language
	if lang != "fr" {
		lang = "en"
	}
	words := briefingText[lang]
	link := m.WebURL + "/" + lang + "/app"
	sentFor := sprintf(words.sentFor, tenantName)
	var text strings.Builder
	text.WriteString(strings.Join(b.Paragraphs, "\n\n") + "\n\n" + words.button + ": " + link + "\n\n")
	text.WriteString("-- \n" + sentFor + "\n")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": lang, "Subject": b.Subject, "Sections": []writSection{
		{Lang: lang, Paragraphs: b.Paragraphs, Link: link, Button: words.button, SentFor: sentFor},
	}})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: b.Subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": b.TenantID.String(), "automatic": string(kindBriefing), "recipient": sendID.String()},
	}
}
