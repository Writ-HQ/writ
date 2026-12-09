package messaging

import (
	"bytes"
	"html/template"
	"net/url"
	"regexp"
	"strings"
)

// Writ's own words in every message, in English and French. The team's
// words are theirs, in whichever languages they wrote.
var footers = map[string]struct{ sentBy, stop, link, test string }{
	"en": {
		sentBy: "This email was sent by %s, %s.",
		stop:   "To stop getting email from %s:",
		link:   "unsubscribe",
		test:   "[Test]",
	},
	"fr": {
		sentBy: "Ce courriel a été envoyé par %s, %s.",
		stop:   "Pour ne plus recevoir de courriels de %s :",
		link:   "se désabonner",
		test:   "[Essai]",
	},
}

// message is what one recipient reads.
type message struct {
	Subject, Text, HTML string
}

// links are where a recipient goes to unsubscribe: the web page linked
// in the footer, and the API address for one-click unsubscribe.
type links struct {
	Page, OneClick string
}

// unsubscribeLinks returns both links for a token. apiURL and webURL are
// the deployment's own addresses, with no trailing slash.
func unsubscribeLinks(apiURL, webURL, language, token string) links {
	locale := "en"
	if language == "fr" {
		locale = "fr"
	}
	q := url.Values{"token": {token}}.Encode()
	return links{
		Page:     webURL + "/" + locale + "/unsubscribe?" + q,
		OneClick: apiURL + "/v1/unsubscribe?" + q,
	}
}

// languagesOf lists the versions a recipient with this language gets.
func languagesOf(language string) []string {
	if language == "both" {
		return []string{"en", "fr"}
	}
	return []string{language}
}

// shownPicture is a mailing's picture as a message shows it: by cid:,
// described in each language the message is written in.
type shownPicture struct {
	Width, Height int
	Alt           map[string]string
}

// shownWidth is the most an email shows a picture across, in CSS pixels.
const shownWidth = 600

// pictureOf returns what render needs to show a mailing's picture, or nil.
func pictureOf(m Mailing) *shownPicture {
	if m.Picture == nil {
		return nil
	}
	return &shownPicture{Width: m.Picture.Width, Height: m.Picture.Height, Alt: m.PictureAlt}
}

// render builds a recipient's message from the mailing's versions in
// their language ("en", "fr" or "both") and the tenant's settings. test
// marks the subject as a test. trackClicks leaves the links in the team's
// text for the provider to count (decision 0044); without it, and always
// for the unsubscribe link, each link is marked ses:no-track, so SES never
// rewrites it whatever the configuration set says.
//
// pic, when not nil, is shown above the text: the message carries it, as
// cid:pictureCID, and the sender adds it.
func render(versions map[string]Content, language string, s Settings, unsubscribe string, test, trackClicks bool, pic *shownPicture) message {
	langs := languagesOf(language)
	var subjects, texts, footerTexts []string
	var sections []htmlSection
	var htmlFooters []htmlFooter
	address := strings.Join(lines(s.PostalAddress), ", ")
	for _, lang := range langs {
		c := versions[lang]
		f := footers[lang]
		subject := c.Subject
		if test {
			subject = f.test + " " + subject
		}
		subjects = append(subjects, subject)
		texts = append(texts, strings.TrimSpace(normalise(c.Body)))
		sentBy := sprintf(f.sentBy, s.FromName, address)
		stop := sprintf(f.stop, s.FromName)
		footerTexts = append(footerTexts, sentBy+"\n"+stop+" "+unsubscribe)
		sections = append(sections, htmlSection{Lang: lang, Paragraphs: paragraphs(c.Body, trackClicks && !test)})
		htmlFooters = append(htmlFooters, htmlFooter{Lang: lang, SentBy: sentBy, Stop: stop, Link: f.link})
	}
	text := strings.Join(texts, "\n\n* * *\n\n") + "\n\n-- \n" + strings.Join(footerTexts, "\n\n") + "\n"

	data := htmlPage{
		Lang: langs[0], Subject: strings.Join(subjects, " / "), Sections: sections, Footers: htmlFooters,
		Unsubscribe: unsubscribe,
	}
	if pic != nil && pic.Width > 0 && pic.Height > 0 {
		w := min(pic.Width, shownWidth)
		var alts []string
		for _, lang := range langs {
			if a := strings.TrimSpace(pic.Alt[lang]); a != "" {
				alts = append(alts, a)
			}
		}
		data.Picture = &htmlPicture{Src: "cid:" + pictureCID, Alt: strings.Join(alts, " / "), Width: w, Height: pic.Height * w / pic.Width}
	}
	var buf bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = page.Execute(&buf, data)
	return message{Subject: strings.Join(subjects, " / "), Text: text, HTML: buf.String()}
}

// sprintf fills the %s placeholders in format with values, in order, in
// one pass: a % or %s in a value (the tenant's own text) stays as it is.
func sprintf(format string, values ...string) string {
	pieces := strings.Split(format, "%s")
	var b strings.Builder
	for i, piece := range pieces {
		b.WriteString(piece)
		if i < len(pieces)-1 && i < len(values) {
			b.WriteString(values[i])
		}
	}
	return b.String()
}

func normalise(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(normalise(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

type htmlPage struct {
	Lang, Subject string
	Picture       *htmlPicture
	Sections      []htmlSection
	Footers       []htmlFooter
	Unsubscribe   string
}

type htmlPicture struct {
	Src           template.URL
	Alt           string
	Width, Height int
}

type htmlSection struct {
	Lang       string
	Paragraphs []template.HTML
}

type htmlFooter struct {
	Lang, SentBy, Stop, Link string
}

var page = template.Must(template.New("mail").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Subject}}</title></head>
<body style="margin:0;padding:24px;background:#ffffff;color:#111111;font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5">
<div style="max-width:600px;margin:0 auto">
{{- with .Picture}}
<img src="{{.Src}}" alt="{{.Alt}}" width="{{.Width}}" height="{{.Height}}" style="display:block;width:100%;max-width:{{.Width}}px;height:auto;border:0;margin:0 0 24px">
{{- end}}
{{- range $i, $s := .Sections}}{{if $i}}
<hr style="border:none;border-top:1px solid #dddddd;margin:24px 0">{{end}}
<div lang="{{$s.Lang}}">{{range $s.Paragraphs}}
<p style="margin:0 0 16px">{{.}}</p>{{end}}
</div>{{end}}
<hr style="border:none;border-top:1px solid #dddddd;margin:32px 0 16px">
{{- range .Footers}}
<p lang="{{.Lang}}" style="margin:0 0 12px;font-size:13px;color:#555555">{{.SentBy}}<br>{{.Stop}} <a ses:no-track href="{{$.Unsubscribe}}" style="color:#555555">{{.Link}}</a></p>
{{- end}}
</div>
</body>
</html>
`))

// A web address in the team's text, made a link in the HTML part. Only
// http and https; a trailing full stop or bracket is not part of it.
var webAddress = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:!?)\]'}]`)

// paragraphs turns the team's plain text into HTML paragraphs: escaped,
// with line breaks kept and web addresses made links, marked not to be
// tracked unless track. Blank lines separate paragraphs.
func paragraphs(body string, track bool) []template.HTML {
	open := `<a ses:no-track href="`
	if track {
		open = `<a href="`
	}
	var out []template.HTML
	for _, para := range strings.Split(normalise(body), "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		var b strings.Builder
		for i, line := range strings.Split(para, "\n") {
			if i > 0 {
				b.WriteString("<br>")
			}
			last := 0
			for _, m := range webAddress.FindAllStringIndex(line, -1) {
				b.WriteString(template.HTMLEscapeString(line[last:m[0]]))
				link := template.HTMLEscapeString(line[m[0]:m[1]])
				b.WriteString(open + link + `" style="color:#111111">` + link + `</a>`)
				last = m[1]
			}
			b.WriteString(template.HTMLEscapeString(line[last:]))
		}
		out = append(out, template.HTML(b.String())) //nolint:gosec // every piece is escaped above
	}
	return out
}
