package messaging

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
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
	// Inline are pictures the HTML shows by cid:, sent inside the
	// message (decision 0052).
	Inline []Inline
}

// Inline is a picture inside a message, which the HTML part names as
// cid:ContentID.
type Inline struct {
	ContentID   string
	ContentType string
	Data        []byte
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
// and an HTML part, and with Inline pictures the two wrapped together with
// them (multipart/related). Every header value is checked for line
// breaks, so no value can add a header.
func (e Email) Bytes(now time.Time) ([]byte, error) {
	for _, in := range e.Inline {
		if strings.ContainsAny(in.ContentID+in.ContentType, "\r\n<> ") || in.ContentID == "" || len(in.Data) == 0 {
			return nil, errors.New("messaging: an inline picture is not valid")
		}
	}
	for _, v := range []string{e.From, e.FromName, e.ReplyTo, e.To, e.Subject, e.Unsubscribe} {
		if strings.ContainsAny(v, "\r\n") {
			return nil, errors.New("messaging: a header value contains a line break")
		}
	}
	if _, err := mail.ParseAddress(e.To); err != nil {
		return nil, fmt.Errorf("%w: the recipient's address is not valid", ErrRejected)
	}
	var buf bytes.Buffer
	outer := multipart.NewWriter(&buf)
	contentType := "multipart/alternative; boundary=" + outer.Boundary()
	if len(e.Inline) > 0 {
		contentType = `multipart/related; type="multipart/alternative"; boundary=` + outer.Boundary()
	}
	headers := map[string]string{
		"From":         fold((&mail.Address{Name: e.FromName, Address: e.From}).String()),
		"To":           (&mail.Address{Address: e.To}).String(),
		"Subject":      fold(mime.QEncoding.Encode("utf-8", e.Subject)),
		"Date":         now.Format(time.RFC1123Z),
		"MIME-Version": "1.0",
		"Content-Type": contentType,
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

	if len(e.Inline) == 0 {
		if err := e.writeAlternative(outer); err != nil {
			return nil, err
		}
	} else {
		// The text and HTML first, as one multipart/alternative part, then
		// each picture, which the HTML names by its Content-ID.
		var alt bytes.Buffer
		inner := multipart.NewWriter(&alt)
		if err := e.writeAlternative(inner); err != nil {
			return nil, err
		}
		w, err := outer.CreatePart(textproto.MIMEHeader{"Content-Type": {"multipart/alternative; boundary=" + inner.Boundary()}})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(alt.Bytes()); err != nil {
			return nil, err
		}
		for _, in := range e.Inline {
			w, err := outer.CreatePart(textproto.MIMEHeader{
				"Content-Type":              {in.ContentType},
				"Content-Transfer-Encoding": {"base64"},
				"Content-ID":                {"<" + in.ContentID + ">"},
				"Content-Disposition":       {"inline"},
			})
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(base64Lines(in.Data)); err != nil {
				return nil, err
			}
		}
	}
	if err := outer.Close(); err != nil {
		return nil, err
	}
	out.Write(buf.Bytes())
	return out.Bytes(), nil
}

// writeAlternative writes the plain text and HTML parts to w, and closes it.
func (e Email) writeAlternative(w *multipart.Writer) error {
	for _, part := range []struct{ kind, content string }{{"text/plain", e.Text}, {"text/html", e.HTML}} {
		pw, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		qp := quotedprintable.NewWriter(pw)
		if _, err := qp.Write([]byte(part.content)); err != nil {
			return err
		}
		if err := qp.Close(); err != nil {
			return err
		}
	}
	return w.Close()
}

// base64Lines encodes data as base64 in lines of 76 characters, as mail
// requires.
func base64Lines(data []byte) []byte {
	enc := base64.StdEncoding.EncodeToString(data)
	var b bytes.Buffer
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.Bytes()
}

// fold puts each encoded word of a header value after the first on a line
// of its own, so that no line is longer than mail allows (998 characters;
// Amazon SES refuses longer ones). A subject of 200 accented letters is
// longer than that once encoded. The space between encoded words is not
// part of the text, so folding there changes nothing a reader sees.
func fold(v string) string {
	return strings.ReplaceAll(v, "?= =?", "?=\r\n =?")
}
