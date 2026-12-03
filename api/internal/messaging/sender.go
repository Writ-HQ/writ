package messaging

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Email is one message, ready to send.
type Email struct {
	// From is the platform's sending address (MAIL_FROM); FromName is the
	// tenant's name for itself.
	From     string
	FromName string
	ReplyTo  string
	To       string
	Subject  string
	Text     string
	HTML     string
	// Unsubscribe is the one-click unsubscribe URL (RFC 8058), or "" for
	// a message that is not to a list, such as a test or an invitation.
	Unsubscribe string
	// Tags name the tenant, mailing and recipient, by id, so that what
	// the provider later reports can be matched. Never personal data.
	Tags map[string]string
}

// Sender hands messages to a mail provider. Amazon SES implements it
// (package messaging/ses, decision 0028); FileSender stands in for it in
// development (decision 0022).
type Sender interface {
	// Send returns the provider's id for the message. ErrRejected means
	// the provider will never take this message; any other error may be
	// temporary, and the message has not been sent.
	Send(ctx context.Context, e Email) (string, error)
}

// ErrRejected is returned by a Sender for a message the provider refuses
// for good, such as one to an address it cannot use.
var ErrRejected = errors.New("messaging: the provider rejected the message")

// FileSender writes each message to a file in Dir, as it would be sent,
// for a developer to open: the stand-in for a mail provider. It is for
// local development only; the files hold personal data.
type FileSender struct {
	Dir string
}

// Send writes the message to Dir and returns the file's name as its id.
func (s FileSender) Send(_ context.Context, e Email) (string, error) {
	raw, err := e.Bytes(time.Now())
	if err != nil {
		return "", err
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	name := time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(id[:]) + ".eml"
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", fmt.Errorf("messaging: making the mail folder: %w", err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, name), raw, 0o600); err != nil {
		return "", fmt.Errorf("messaging: writing a message: %w", err)
	}
	return name, nil
}

// Bytes returns the message in Internet message format, with a plain text
// and an HTML part. Every header value is checked for line breaks, so no
// value can add a header.
func (e Email) Bytes(now time.Time) ([]byte, error) {
	for _, v := range []string{e.From, e.FromName, e.ReplyTo, e.To, e.Subject, e.Unsubscribe} {
		if strings.ContainsAny(v, "\r\n") {
			return nil, errors.New("messaging: a header value contains a line break")
		}
	}
	if _, err := mail.ParseAddress(e.To); err != nil {
		return nil, fmt.Errorf("%w: the recipient's address is not valid", ErrRejected)
	}
	var buf bytes.Buffer
	body := multipart.NewWriter(&buf)
	headers := map[string]string{
		"From":         fold((&mail.Address{Name: e.FromName, Address: e.From}).String()),
		"To":           (&mail.Address{Address: e.To}).String(),
		"Subject":      fold(mime.QEncoding.Encode("utf-8", e.Subject)),
		"Date":         now.Format(time.RFC1123Z),
		"MIME-Version": "1.0",
		"Content-Type": "multipart/alternative; boundary=" + body.Boundary(),
	}
	if e.ReplyTo != "" {
		headers["Reply-To"] = (&mail.Address{Address: e.ReplyTo}).String()
	}
	if e.Unsubscribe != "" {
		headers["List-Unsubscribe"] = "<" + e.Unsubscribe + ">"
		headers["List-Unsubscribe-Post"] = "List-Unsubscribe=One-Click"
	}
	var out bytes.Buffer
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&out, "%s: %s\r\n", name, headers[name])
	}
	out.WriteString("\r\n")

	for _, part := range []struct{ kind, content string }{{"text/plain", e.Text}, {"text/html", e.HTML}} {
		w, err := body.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(part.content)); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	out.Write(buf.Bytes())
	return out.Bytes(), nil
}

// fold puts each encoded word of a header value after the first on a line
// of its own, so that no line is longer than mail allows (998 characters;
// Amazon SES refuses longer ones). A subject of 200 accented letters is
// longer than that once encoded. The space between encoded words is not
// part of the text, so folding there changes nothing a reader sees.
func fold(v string) string {
	return strings.ReplaceAll(v, "?= =?", "?=\r\n =?")
}
