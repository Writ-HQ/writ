package messaging

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// The functions in this file are for other modules, such as forms, that
// send a message someone asked for. They are not mailings: one message to
// one person, in their language, with no unsubscribe link, since there is
// nothing to unsubscribe from.

// SettingsFor returns the tenant's mail settings, or nil if they are not
// set, inside the caller's transaction for the tenant.
func SettingsFor(ctx context.Context, tx pgx.Tx) (*Settings, error) {
	row, err := messagingdb.New(tx).GetMailSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrap("reading mail settings", err)
	}
	s := toSettings(row)
	if s.SendFrom, err = sendingAddress(ctx, messagingdb.New(tx)); err != nil {
		return nil, err
	}
	return &s, nil
}

// Notice is one message to one person who asked for it.
type Notice struct {
	To string
	// Language is "en" or "fr".
	Language string
	Subject  string
	// Paragraphs come before the link; After comes after it. A notice
	// with no Link has no button.
	Paragraphs []string
	Link       string
	LinkText   string
	After      []string
	Tags       map[string]string
}

// SendNotice sends a notice from the tenant, by the settings' name, with
// the footer saying who sent it and where they are.
func (m Mailer) SendNotice(ctx context.Context, s Settings, n Notice) (string, error) {
	if m.Sender == nil {
		return "", errNoMailer
	}
	f, ok := footers[n.Language]
	if !ok {
		f = footers["en"]
	}
	sentBy := sprintf(f.sentBy, s.FromName, strings.Join(lines(s.PostalAddress), ", "))
	var text strings.Builder
	for _, p := range n.Paragraphs {
		text.WriteString(p + "\n\n")
	}
	if n.Link != "" {
		text.WriteString(n.Link + "\n\n")
	}
	for _, p := range n.After {
		text.WriteString(p + "\n\n")
	}
	text.WriteString("-- \n" + sentBy + "\n")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = noticePage.Execute(&html, map[string]any{
		"Lang": n.Language, "Subject": n.Subject, "Paragraphs": n.Paragraphs, "Link": n.Link,
		"LinkText": n.LinkText, "After": n.After, "SentBy": sentBy,
	})
	return m.Sender.Send(ctx, Email{
		From: m.fromFor(s), FromName: s.FromName, ReplyTo: s.ReplyTo, To: n.To, Subject: n.Subject,
		Text: text.String(), HTML: html.String(), Tags: n.Tags,
	})
}

var noticePage = template.Must(template.New("notice").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Subject}}</title></head>
<body style="margin:0;padding:24px;background:#ffffff;color:#111111;font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5">
<div style="max-width:600px;margin:0 auto">
{{- range .Paragraphs}}
<p style="margin:0 0 16px">{{.}}</p>{{end}}
{{- if .Link}}
<p style="margin:24px 0"><a href="{{.Link}}" style="display:inline-block;padding:12px 20px;background:#111111;color:#ffffff;text-decoration:none;border-radius:6px">{{.LinkText}}</a></p>{{end}}
{{- range .After}}
<p style="margin:0 0 16px;color:#555555">{{.}}</p>{{end}}
<hr style="border:none;border-top:1px solid #dddddd;margin:32px 0 16px">
<p style="margin:0;font-size:13px;color:#555555">{{.SentBy}}</p>
</div>
</body>
</html>
`))

// Suppressed says whether the mail provider reported the address as
// bounced or complained about, for the tenant of tx: a message the person
// asked for, such as an event's reminder, is not sent to it either.
func Suppressed(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, address string) (bool, error) {
	got, err := messagingdb.New(tx).SuppressedAmong(ctx, [][]byte{addressHash(tenantID, address)})
	return len(got) > 0, err
}

// SuppressImported suppresses addresses an import found bounced, such as
// Mailchimp's cleaned contacts (decision 0092), for the tenant of tx, in
// the import's transaction: mailings, tests and automatic emails skip
// them as they skip a bounce. An address already suppressed stays as it
// is. It returns how many were new.
func SuppressImported(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, addresses []string) (int, error) {
	q := messagingdb.New(tx)
	n := 0
	for _, a := range addresses {
		h := addressHash(tenantID, a)
		got, err := q.SuppressedAmong(ctx, [][]byte{h})
		if err != nil {
			return n, err
		}
		if len(got) > 0 {
			continue
		}
		if err := q.Suppress(ctx, messagingdb.SuppressParams{AddressHash: h, Reason: "imported"}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
