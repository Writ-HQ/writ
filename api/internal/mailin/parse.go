// Package mailin receives email forwarded to a tenant's case mailbox
// (decision 0037): it reads a message (Parse), and takes messages from
// where the provider leaves them (SES through S3, SNS and SQS; or a folder
// in development) and hands each to a Receiver.
//
// Everything in a message is personal data. Nothing from it is ever
// logged: not an address, a subject, a name or a line of text.
package mailin

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
)

// MaxMessageBytes is the largest message Writ reads: room for a few
// documents of 5 MB, base64-encoded.
const MaxMessageBytes = 15 << 20

// Limits on a message's structure, against one built to exhaust the parser.
const (
	maxDepth = 6
	maxParts = 200
)

// Message is what Writ reads from an email.
type Message struct {
	// MessageID is the Message-ID header, or a hash of the message when
	// it has none, so the same message is recognised when it comes again.
	MessageID string
	// From is the sender's address, lower case.
	From    string
	Subject string
	Date    time.Time
	// Text is the message's text: its plain text part, or its HTML part
	// as text, followed by any message forwarded as an attachment.
	Text        string
	Attachments []Attachment
}

// Attachment is a file in a message.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// ErrNotAMessage means the bytes are not an email Writ can read.
var ErrNotAMessage = errors.New("mailin: not a readable email")

// ErrTooLarge means the message is over MaxMessageBytes.
var ErrTooLarge = errors.New("mailin: the message is too large")

// Parse reads a raw message (RFC 5322 with MIME).
func Parse(raw []byte) (Message, error) {
	if len(raw) > MaxMessageBytes {
		return Message{}, ErrTooLarge
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, fmt.Errorf("%w: %v", ErrNotAMessage, err) //nolint:errorlint // the cause is detail only
	}
	out := Message{Subject: decodeHeader(m.Header.Get("Subject"))}
	from, err := mail.ParseAddress(decodeHeader(m.Header.Get("From")))
	if err != nil {
		return Message{}, fmt.Errorf("%w: no single sender", ErrNotAMessage)
	}
	out.From = strings.ToLower(from.Address)
	if d, err := m.Header.Date(); err == nil {
		out.Date = d
	}
	out.MessageID = strings.TrimSpace(m.Header.Get("Message-Id"))
	if out.MessageID == "" || len(out.MessageID) > 998 {
		sum := sha256.Sum256(raw)
		out.MessageID = "sha256:" + hex.EncodeToString(sum[:])
	}
	w := walker{}
	if err := w.part(asHeader(m.Header), m.Body, 0); err != nil {
		return Message{}, err
	}
	out.Text = w.text()
	out.Attachments = w.attachments
	return out, nil
}

type header interface{ Get(string) string }

func asHeader(h mail.Header) header { return h }

type walker struct {
	plain, html []string
	forwarded   []string
	attachments []Attachment
	parts       int
}

func (w *walker) text() string {
	body := strings.Join(w.plain, "\n\n")
	if strings.TrimSpace(body) == "" {
		body = strings.Join(w.html, "\n\n")
	}
	all := append([]string{strings.TrimSpace(body)}, w.forwarded...)
	return strings.TrimSpace(strings.Join(all, "\n\n"))
}

func (w *walker) part(h header, body io.Reader, depth int) error {
	w.parts++
	if depth > maxDepth || w.parts > maxParts {
		return fmt.Errorf("%w: too deeply nested", ErrNotAMessage)
	}
	mediaType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		mediaType, params = "text/plain", map[string]string{}
	}
	disposition, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	name := decodeHeader(dparams["filename"])
	if name == "" {
		name = decodeHeader(params["name"])
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return fmt.Errorf("%w: a multipart without a boundary", ErrNotAMessage)
		}
		r := multipart.NewReader(body, boundary)
		for {
			p, err := r.NextRawPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("%w: %v", ErrNotAMessage, err) //nolint:errorlint // detail only
			}
			if err := w.part(p.Header, p, depth+1); err != nil {
				return err
			}
		}
	}

	data, err := io.ReadAll(io.LimitReader(decodeTransfer(h.Get("Content-Transfer-Encoding"), body), MaxMessageBytes+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotAMessage, err) //nolint:errorlint // detail only
	}
	attached := disposition == "attachment" || name != ""

	switch {
	case mediaType == "message/rfc822":
		// A message forwarded as an attachment: its text joins the
		// email's, and its files are the email's files.
		inner, err := mail.ReadMessage(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		sub := walker{parts: w.parts}
		if err := sub.part(asHeader(inner.Header), inner.Body, depth+1); err != nil {
			return err
		}
		w.parts = sub.parts
		head := []string{"---------- Forwarded message ----------"}
		for _, k := range []string{"From", "Date", "Subject", "To"} {
			if v := decodeHeader(inner.Header.Get(k)); v != "" {
				head = append(head, k+": "+v)
			}
		}
		w.forwarded = append(w.forwarded, strings.Join(head, "\n")+"\n\n"+sub.text())
		w.attachments = append(w.attachments, sub.attachments...)
	case !attached && mediaType == "text/plain":
		w.plain = append(w.plain, toUTF8(data, params["charset"]))
	case !attached && mediaType == "text/html":
		w.html = append(w.html, htmlToText(toUTF8(data, params["charset"])))
	default:
		if name == "" {
			name = "attachment"
		}
		w.attachments = append(w.attachments, Attachment{Name: name, ContentType: mediaType, Data: data})
	}
	return nil
}

func decodeTransfer(encoding string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &lenientBase64{r: r})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// lenientBase64 drops the line breaks and spaces base64 in email carries.
type lenientBase64 struct{ r io.Reader }

func (l *lenientBase64) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	j := 0
	for _, b := range p[:n] {
		if b != '\r' && b != '\n' && b != ' ' && b != '\t' {
			p[j] = b
			j++
		}
	}
	if j == 0 && err == nil && n > 0 {
		return l.Read(p)
	}
	return j, err
}

var wordDecoder = &mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(input), nil
}}

// decodeHeader turns =?charset?...?= words into text; it is left as it was
// when it cannot be.
func decodeHeader(v string) string {
	d, err := wordDecoder.DecodeHeader(v)
	if err != nil {
		return strings.TrimSpace(v)
	}
	return strings.TrimSpace(d)
}

// toUTF8 decodes text in charset; text in an unknown one is kept where it
// is valid UTF-8.
func toUTF8(data []byte, charset string) string {
	charset = strings.ToLower(strings.TrimSpace(charset))
	if charset != "" && charset != "utf-8" && charset != "us-ascii" {
		if enc, err := htmlindex.Get(charset); err == nil {
			if out, err := enc.NewDecoder().Bytes(data); err == nil {
				data = out
			}
		}
	}
	return strings.ToValidUTF8(strings.ReplaceAll(string(data), "\r\n", "\n"), "�")
}

var (
	htmlDrop   = regexp.MustCompile(`(?is)<(script|style|head|title)\b.*?</(script|style|head|title)\s*>`)
	htmlBreak  = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|tr|h[1-6]|blockquote)\s*>`)
	htmlTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlBlanks = regexp.MustCompile(`\n[ \t]*\n([ \t]*\n)+`)
	htmlSpaces = regexp.MustCompile(`[ \t\x{00A0}]+`)
)

// htmlToText is an HTML part as plain text: the words and the line breaks,
// nothing that runs or draws. The web app shows it as text, never as HTML.
func htmlToText(s string) string {
	s = htmlDrop.ReplaceAllString(s, "")
	s = htmlBreak.ReplaceAllString(s, "\n")
	s = htmlTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = htmlSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	s = strings.Join(lines, "\n")
	return strings.TrimSpace(htmlBlanks.ReplaceAllString(s, "\n\n"))
}

// Truncate cuts s to at most n characters.
func Truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
