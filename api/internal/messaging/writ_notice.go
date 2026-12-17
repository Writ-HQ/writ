package messaging

import (
	"bytes"
	"context"
	"strings"
)

// WritNotice is one email from Writ itself to one person, in one
// language (decision 0093), with a link into the web app.
type WritNotice struct {
	To string
	// Language is the email's only language: "fr", or English for
	// anything else.
	Language string
	// Words in "en" and "fr".
	Words map[string]WritWords
	// Path follows /en or /fr in the web app's address.
	Path string
}

// WritWords are a WritNotice's words in one language.
type WritWords struct {
	Subject    string
	Paragraphs []string
	// Button is the link's words; "" for no link.
	Button string
	// After comes after the link; "" for nothing.
	After string
}

var sentByWrit = map[string]string{"en": "Sent by Writ.", "fr": "Envoyé par Writ."}

// SendWrit sends the notice. Its links are never tracked.
func (m Mailer) SendWrit(ctx context.Context, n WritNotice) error {
	if m.Sender == nil {
		return errNoMailer
	}
	_, err := m.Sender.Send(ctx, m.writNotice(n))
	return err
}

func (m Mailer) writNotice(n WritNotice) Email {
	order := []string{oneLanguage(n.Language)}
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range order {
		words := n.Words[lang]
		link := m.WebURL + "/" + lang + n.Path
		subjects = append(subjects, words.Subject)
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(strings.Join(words.Paragraphs, "\n\n") + "\n\n")
		if words.Button != "" {
			text.WriteString(words.Button + ": " + link + "\n\n")
		}
		if words.After != "" {
			text.WriteString(words.After + "\n\n")
		}
		text.WriteString("-- \n" + sentByWrit[lang] + "\n")
		sections = append(sections, writSection{
			Lang: lang, Paragraphs: words.Paragraphs, Link: link, Button: words.Button, After: words.After, SentFor: sentByWrit[lang],
		})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": order[0], "Subject": subject, "Sections": sections})
	return Email{From: m.From, FromName: "Writ", To: n.To, Subject: subject, Text: text.String(), HTML: html.String()}
}

// oneLanguage is the language of an email Writ writes in one language:
// "fr" for French, "en" for anything else.
func oneLanguage(lang string) string {
	if lang == "fr" {
		return "fr"
	}
	return "en"
}
