package messaging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var settings = Settings{FromName: "Example Office", ReplyTo: "office@example.test", PostalAddress: "1 Example St\nOttawa ON  K1A 0A1"}

var versions = map[string]Content{
	"en": {Subject: "Town hall", Body: "Join us on Monday.\n\nDetails: https://example.test/town-hall."},
	"fr": {Subject: "Assemblée publique", Body: "Joignez-vous à nous lundi."},
}

func TestRenderOneLanguage(t *testing.T) {
	msg := render(versions, "fr", settings, "https://app.example.test/fr/unsubscribe?token=abc", false, false, nil)
	if msg.Subject != "Assemblée publique" {
		t.Errorf("subject = %q", msg.Subject)
	}
	wantText := "Joignez-vous à nous lundi.\n\n-- \n" +
		"Ce courriel a été envoyé par Example Office, 1 Example St, Ottawa ON  K1A 0A1.\n" +
		"Pour ne plus recevoir de courriels de Example Office : https://app.example.test/fr/unsubscribe?token=abc\n"
	if msg.Text != wantText {
		t.Errorf("text = %q, want %q", msg.Text, wantText)
	}
	for _, want := range []string{`<html lang="fr">`, "se désabonner", `href="https://app.example.test/fr/unsubscribe?token=abc"`} {
		if !strings.Contains(msg.HTML, want) {
			t.Errorf("HTML lacks %q:\n%s", want, msg.HTML)
		}
	}
	if strings.Contains(msg.Text, "Town hall") || strings.Contains(msg.HTML, "unsubscribe</a>") {
		t.Error("a French reader got English")
	}
}

func TestRenderBothLanguages(t *testing.T) {
	msg := render(versions, "both", settings, "https://app.example.test/en/unsubscribe?token=abc", false, false, nil)
	if msg.Subject != "Town hall / Assemblée publique" {
		t.Errorf("subject = %q", msg.Subject)
	}
	en := strings.Index(msg.Text, "Join us")
	fr := strings.Index(msg.Text, "Joignez-vous")
	if en < 0 || fr < en || !strings.Contains(msg.Text, "* * *") {
		t.Errorf("text does not give English then French: %q", msg.Text)
	}
	for _, want := range []string{"This email was sent by", "Ce courriel a été envoyé par", ">unsubscribe</a>", ">se désabonner</a>"} {
		if !strings.Contains(msg.Text+msg.HTML, want) {
			t.Errorf("message lacks %q", want)
		}
	}
}

func TestRenderTest(t *testing.T) {
	if got := render(versions, "en", settings, "x", true, false, nil).Subject; got != "[Test] Town hall" {
		t.Errorf("subject = %q", got)
	}
	if got := render(versions, "fr", settings, "x", true, false, nil).Subject; got != "[Essai] Assemblée publique" {
		t.Errorf("subject = %q", got)
	}
}

func TestRenderEscapesTheTeamsText(t *testing.T) {
	v := map[string]Content{"en": {Subject: "<b>Hi</b>", Body: "a <script>alert(1)</script> & b\nnext line\n\njavascript:alert(1) " +
		"see https://example.test/a?b=1&c=2. and (https://example.test/x)"}}
	s := settings
	s.FromName = `100% <Office> "%s"`
	msg := render(v, "en", s, "https://app.example.test/en/unsubscribe?token=abc", false, false, nil)
	for _, bad := range []string{"<script>", "<b>Hi</b>", "<Office>", `href="javascript`} {
		if strings.Contains(msg.HTML, bad) {
			t.Errorf("HTML holds %q unescaped:\n%s", bad, msg.HTML)
		}
	}
	for _, want := range []string{
		"a &lt;script&gt;alert(1)&lt;/script&gt; &amp; b<br>next line",
		`<a ses:no-track href="https://example.test/a?b=1&amp;c=2" style="color:#111111">https://example.test/a?b=1&amp;c=2</a>.`,
		`(<a ses:no-track href="https://example.test/x" style="color:#111111">https://example.test/x</a>)`,
		`This email was sent by 100% &lt;Office&gt; &#34;%s&#34;`,
	} {
		if !strings.Contains(msg.HTML, want) {
			t.Errorf("HTML lacks %q:\n%s", want, msg.HTML)
		}
	}
	// A %s in the name is not a placeholder for the address.
	if !strings.Contains(msg.Text, `This email was sent by 100% <Office> "%s", 1 Example St`) {
		t.Errorf("text = %q", msg.Text)
	}
}

func TestUnsubscribeLinks(t *testing.T) {
	l := unsubscribeLinks("https://api.example.test", "https://app.example.test", "fr", "a-b_c")
	if l.Page != "https://app.example.test/fr/unsubscribe?token=a-b_c" || l.OneClick != "https://api.example.test/v1/unsubscribe?token=a-b_c" {
		t.Errorf("links = %+v", l)
	}
	if l := unsubscribeLinks("https://api.example.test", "https://app.example.test", "both", "t"); !strings.Contains(l.Page, "/en/") {
		t.Errorf("both = %q, want the English page", l.Page)
	}
}

func TestRecipientLanguage(t *testing.T) {
	for _, tc := range []struct {
		lang         contacts.Language
		hasEN, hasFR bool
		want         string
	}{
		{contacts.LanguageEnglish, true, true, "en"},
		{contacts.LanguageFrench, true, true, "fr"},
		{contacts.LanguageUnknown, true, true, "both"},
		{contacts.LanguageFrench, true, false, "en"},
		{contacts.LanguageEnglish, false, true, "fr"},
		{contacts.LanguageUnknown, true, false, "en"},
		{contacts.LanguageUnknown, false, true, "fr"},
	} {
		if got := recipientLanguage(tc.lang, tc.hasEN, tc.hasFR); got != tc.want {
			t.Errorf("recipientLanguage(%s, %v, %v) = %s, want %s", tc.lang, tc.hasEN, tc.hasFR, got, tc.want)
		}
	}
}

func TestReachable(t *testing.T) {
	for _, tc := range []struct {
		email        string
		consent      contacts.ConsentStatus
		requireOptIn bool
		want         bool
	}{
		{"sam@example.test", contacts.OptedIn, true, true},
		{"sam@example.test", contacts.OptedIn, false, true},
		{"sam@example.test", contacts.NotAsked, true, false},
		{"sam@example.test", contacts.NotAsked, false, true},
		{"sam@example.test", contacts.OptedOut, true, false},
		{"sam@example.test", contacts.OptedOut, false, false},
		{"", contacts.OptedIn, true, false},
		{"", contacts.NotAsked, false, false},
	} {
		p := contacts.Emailable{ID: uuid.New(), Email: tc.email, Consent: tc.consent}
		if got := reachable(p, tc.requireOptIn); got != tc.want {
			t.Errorf("reachable(%q, %s, require_opt_in %v) = %v, want %v", tc.email, tc.consent, tc.requireOptIn, got, tc.want)
		}
	}
}

func TestTooSlow(t *testing.T) {
	live := context.Background()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	other := errors.New("other")
	for _, tc := range []struct {
		caller context.Context
		err    error
		want   error
	}{
		{live, nil, nil},
		{live, other, other},
		{live, fmt.Errorf("listing people: %w", context.DeadlineExceeded), ErrCountTooSlow},
		// The caller went away: not the count's own limit.
		{gone, fmt.Errorf("listing people: %w", context.DeadlineExceeded), context.DeadlineExceeded},
	} {
		if got := tooSlow(tc.caller, tc.err); !errors.Is(got, tc.want) {
			t.Errorf("tooSlow(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
	if status, body := problem(context.Background(), ErrCountTooSlow); status != http.StatusServiceUnavailable || body.Code != apierror.ServiceUnavailable {
		t.Errorf("problem(ErrCountTooSlow) = %d %s", status, body.Code)
	}
}

func TestTokens(t *testing.T) {
	token, hash, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || len(hash) != 32 || !bytes.Equal(tokenHash(token), hash) {
		t.Errorf("token %q, hash %x, rehashed %x", token, hash, tokenHash(token))
	}
	other, _, _ := newToken()
	if other == token {
		t.Error("two tokens are the same")
	}
	for _, bad := range []string{"", "test", token + "A", token[:42], "!" + token[1:], strings.Repeat("A", 44)} {
		if tokenHash(bad) != nil {
			t.Errorf("tokenHash(%q) is not nil", bad)
		}
	}
}

func TestAddressHash(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if !bytes.Equal(addressHash(a, "Alex@Example.test "), addressHash(a, "alex@example.test")) {
		t.Error("case or spaces change the hash")
	}
	if bytes.Equal(addressHash(a, "alex@example.test"), addressHash(b, "alex@example.test")) {
		t.Error("two tenants hash an address alike")
	}
}

func TestEmailBytes(t *testing.T) {
	e := Email{
		From: "mail@example.test", FromName: "Bureau d'Example", ReplyTo: "office@example.test", To: "alex@example.test",
		Subject: "Assemblée publique", Text: "Bonjour à tous", HTML: "<p>Bonjour à tous</p>",
		Unsubscribe: "https://api.example.test/v1/unsubscribe?token=abc",
	}
	raw, err := e.Bytes(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	h := msg.Header
	subject, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if err != nil || subject != "Assemblée publique" {
		t.Errorf("subject = %q (%v)", subject, err)
	}
	from, err := h.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "Bureau d'Example" || from[0].Address != "mail@example.test" {
		t.Errorf("from = %v (%v)", from, err)
	}
	if h.Get("Reply-To") != "<office@example.test>" || h.Get("To") != "<alex@example.test>" ||
		h.Get("List-Unsubscribe") != "<https://api.example.test/v1/unsubscribe?token=abc>" ||
		h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || h.Get("Date") != "Wed, 02 Dec 2026 09:00:00 +0000" {
		t.Errorf("headers = %v", h)
	}
	mediaType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("content type = %q (%v)", mediaType, err)
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for _, want := range []struct{ kind, body string }{{"text/plain", e.Text}, {"text/html", e.HTML}} {
		p, err := parts.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil || !strings.HasPrefix(p.Header.Get("Content-Type"), want.kind) || string(body) != want.body {
			t.Errorf("part %s = %q (%v)", p.Header.Get("Content-Type"), body, err)
		}
	}

	// A test message has no one-click header.
	e.Unsubscribe = ""
	raw, _ = e.Bytes(time.Now())
	if bytes.Contains(raw, []byte("List-Unsubscribe")) {
		t.Error("a message without an unsubscribe link has the header")
	}
}

// A long accented subject and name are folded: no line of the message is
// longer than mail allows, and they read back unchanged.
func TestEmailBytesFoldsLongHeaders(t *testing.T) {
	e := Email{
		From: "mail@example.test", FromName: strings.TrimSpace(strings.Repeat("Député·e ", 12)), To: "alex@example.test",
		Subject: strings.Repeat("é", 200), Text: "Bonjour",
	}
	raw, err := e.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line is %d characters long", len(line))
		}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != e.Subject {
		t.Errorf("subject = %q (%v)", subject, err)
	}
	from, err := msg.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != e.FromName {
		t.Errorf("from = %v (%v)", from, err)
	}
}

func TestEmailBytesRefusesBadHeaders(t *testing.T) {
	good := Email{From: "mail@example.test", FromName: "Office", To: "alex@example.test", Subject: "Hi"}
	for name, change := range map[string]func(*Email){
		"subject":   func(e *Email) { e.Subject = "Hi\r\nBcc: someone@example.test" },
		"from name": func(e *Email) { e.FromName = "Office\nBcc: x@example.test" },
		"reply to":  func(e *Email) { e.ReplyTo = "a@example.test\r\nX: y" },
	} {
		e := good
		change(&e)
		if _, err := e.Bytes(time.Now()); err == nil || errors.Is(err, ErrRejected) {
			t.Errorf("%s: error = %v, want a refusal", name, err)
		}
	}
	e := good
	e.To = "not an address"
	if _, err := e.Bytes(time.Now()); !errors.Is(err, ErrRejected) {
		t.Errorf("bad recipient: error = %v, want ErrRejected", err)
	}
}

func TestFileSender(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mail")
	id, err := FileSender{Dir: dir}.Send(t.Context(), Email{From: "mail@example.test", To: "alex@example.test", Subject: "Hi", Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, id))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(id, ".eml") || info.Mode().Perm() != 0o600 {
		t.Errorf("file %s has mode %v", id, info.Mode().Perm())
	}
	if _, err := (FileSender{Dir: dir}).Send(t.Context(), Email{From: "mail@example.test", To: "nobody"}); !errors.Is(err, ErrRejected) {
		t.Errorf("bad recipient: error = %v, want ErrRejected", err)
	}
}

func TestNewMailer(t *testing.T) {
	m, err := NewMailer("mail@example.test", FileSender{Dir: "/tmp/mail"}, "https://api.example.test/", "http://localhost:3000")
	if err != nil {
		t.Fatal(err)
	}
	if m.From != "mail@example.test" || m.APIURL != "https://api.example.test" || m.WebURL != "http://localhost:3000" || m.Sender == nil {
		t.Errorf("mailer = %+v", m)
	}
	_, err = NewMailer("Writ <mail@example.test>", nil, "ftp://api.example.test", "example.test")
	for _, name := range []string{"MAIL_FROM", "mail provider", "PUBLIC_API_URL", "WEB_URL"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("error %v does not name %s", err, name)
		}
	}
}

// Without MAIL_FROM, nothing can be sent, and the API says so before
// touching the database.
func TestMailOff(t *testing.T) {
	h := NewHandler(NewService(nil, nil, false))
	email := "admin@example.test"
	ctx := auth.ContextWithUser(context.Background(), auth.User{ID: uuid.New(), Email: &email})
	ctx = tenants.ContextWithMembership(ctx, tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleOwner})
	send, err := h.SendMailing(ctx, oapi.SendMailingRequestObject{MailingId: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := send.(oapi.SendMailing503JSONResponse)
	if !ok || got.Code != apierror.ProviderNotConfigured {
		t.Errorf("send = %#v, want 503", send)
	}
	test, err := h.TestMailing(ctx, oapi.TestMailingRequestObject{MailingId: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := test.(oapi.TestMailing503JSONResponse); !ok {
		t.Errorf("test = %#v, want 503", test)
	}
	if status, body := problem(ctx, ErrMailOff); status != http.StatusServiceUnavailable || body.Code != apierror.ProviderNotConfigured {
		t.Errorf("problem(ErrMailOff) = %d %q, want 503 provider_not_configured", status, body.Code)
	}
}

// Decision 0044: links are left for the provider to count only when click
// tracking is on, never the unsubscribe link, and never in a test.
func TestRenderClickTracking(t *testing.T) {
	const unsubscribe = "https://app.example.test/en/unsubscribe?token=abc"
	body := `href="https://example.test/town-hall"`
	off := render(versions, "en", settings, unsubscribe, false, false, nil).HTML
	if !strings.Contains(off, `<a ses:no-track `+body) {
		t.Errorf("with tracking off, a link is not marked:\n%s", off)
	}
	on := render(versions, "en", settings, unsubscribe, false, true, nil).HTML
	if !strings.Contains(on, `<a `+body) || strings.Contains(on, `<a ses:no-track `+body) {
		t.Errorf("with tracking on, the link is still marked:\n%s", on)
	}
	for _, html := range []string{off, on, render(versions, "en", settings, unsubscribe, true, true, nil).HTML} {
		if !strings.Contains(html, `<a ses:no-track href="`+unsubscribe+`"`) {
			t.Errorf("the unsubscribe link is not marked:\n%s", html)
		}
	}
	if test := render(versions, "en", settings, unsubscribe, true, true, nil).HTML; !strings.Contains(test, `<a ses:no-track `+body) {
		t.Errorf("a test mailing's link is tracked:\n%s", test)
	}
	// The plain-text part is never changed.
	if a, b := render(versions, "en", settings, unsubscribe, false, false, nil).Text, render(versions, "en", settings, unsubscribe, false, true, nil).Text; a != b {
		t.Errorf("text differs: %q vs %q", a, b)
	}
}
