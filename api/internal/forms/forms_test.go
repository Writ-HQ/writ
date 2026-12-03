package forms

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/contacts"
)

func goodDraft() Draft {
	return Draft{
		Name:   "Newsletter",
		EN:     Content{Title: "Get our newsletter", Intro: "Once a month.\r\nNo more."},
		FR:     Content{Title: "Recevez notre bulletin", Intro: ""},
		Status: StatusOpen,
	}
}

func TestValidDraft(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	d := goodDraft()
	d.Name = "  Newsletter  "
	d.TagIDs = []uuid.UUID{b, a, b}
	got, err := validDraft(d)
	if err != nil {
		t.Fatalf("validDraft() = %v", err)
	}
	if got.Name != "Newsletter" || got.EN.Intro != "Once a month.\nNo more." || len(got.TagIDs) != 2 {
		t.Errorf("validDraft() = %+v", got)
	}
	if got, _ := validDraft(goodDraft()); got.TagIDs == nil {
		t.Error("TagIDs is nil, want empty")
	}

	tags := make([]uuid.UUID, MaxTags+1)
	for i := range tags {
		tags[i] = uuid.New()
	}
	tests := []struct {
		name   string
		change func(*Draft)
		field  string
	}{
		{"no name", func(d *Draft) { d.Name = " " }, "name"},
		{"long name", func(d *Draft) { d.Name = strings.Repeat("é", MaxNameRunes+1) }, "name"},
		{"no English title", func(d *Draft) { d.EN.Title = "" }, "en.title"},
		{"a title on two lines", func(d *Draft) { d.FR.Title = "Recevez\nnotre bulletin" }, "fr.title"},
		{"long intro", func(d *Draft) { d.FR.Intro = strings.Repeat("a", MaxIntroRunes+1) }, "fr.intro"},
		{"both titles missing reports English", func(d *Draft) { d.EN.Title, d.FR.Title = "", "" }, "en.title"},
		{"unknown status", func(d *Draft) { d.Status = "paused" }, "status"},
		{"too many tags", func(d *Draft) { d.TagIDs = tags }, "tag_ids"},
	}
	for _, tt := range tests {
		d := goodDraft()
		tt.change(&d)
		_, err := validDraft(d)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("%s: error = %v, want field %s", tt.name, err, tt.field)
		}
	}
}

func TestNewKey(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		key, err := newKey()
		if err != nil {
			t.Fatal(err)
		}
		if len(key) != 12 || strings.Trim(key, keyAlphabet) != "" {
			t.Fatalf("key %q", key)
		}
		if seen[key] {
			t.Fatalf("key %q twice", key)
		}
		seen[key] = true
	}
	// The alphabet leaves out what is easily misread.
	for _, c := range "lo01" {
		if strings.ContainsRune(keyAlphabet, c) {
			t.Errorf("the alphabet has %q", c)
		}
	}
}

func TestTokens(t *testing.T) {
	token, hash, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != 32 || string(tokenHash(token)) != string(hash) {
		t.Errorf("tokenHash(token) does not match the hash kept")
	}
	for _, bad := range []string{"", "not a token", token[:20], token + "A", strings.ReplaceAll(token, token[:1], "+")} {
		if bad != token && tokenHash(bad) != nil && string(tokenHash(bad)) == string(hash) {
			t.Errorf("tokenHash(%q) matches", bad)
		}
	}
	for _, bad := range []string{"", "!!!", token[:20]} {
		if tokenHash(bad) != nil {
			t.Errorf("tokenHash(%q) = non-nil", bad)
		}
	}
}

func TestFill(t *testing.T) {
	// One pass: a value holding %s is not filled in again.
	if got := fill("%s, through “%s”.", "Bureau %s", "Newsletter"); got != "Bureau %s, through “Newsletter”." {
		t.Errorf("fill() = %q", got)
	}
	if got := fill("100% sure: %s", "yes"); got != "100% sure: yes" {
		t.Errorf("fill() = %q", got)
	}
}

func TestLinkWordsAreInBothLanguages(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		w, ok := linkWords[lang]
		if !ok || w.subject == "" || w.hello == "" || w.asked == "" || w.button == "" || w.ignore == "" {
			t.Errorf("%s: missing words: %+v", lang, w)
		}
		if strings.Count(w.subject, "%s") != 1 || strings.Count(w.asked, "%s") != 2 {
			t.Errorf("%s: placeholders are wrong", lang)
		}
	}
	if linkWords["en"] == linkWords["fr"] {
		t.Error("the French words are the English ones")
	}
}

func TestWrapKeepsTheModulesErrors(t *testing.T) {
	for _, err := range []error{ErrNotFound, ErrForbidden, ErrMailOff, ErrNoSettings, ErrInvalidCursor} {
		if got := wrap("doing", err); got != err { //nolint:errorlint // the very same error, not one wrapping it
			t.Errorf("wrap(%v) = %v", err, got)
		}
	}
	got := wrap("doing", &contacts.InvalidError{Field: "email", Required: true, Message: "email is required."})
	var invalidErr *InvalidError
	if !errors.As(got, &invalidErr) || invalidErr.Field != "email" || !invalidErr.Required {
		t.Errorf("wrap(contacts error) = %v", got)
	}
	other := errors.New("boom")
	if got := wrap("doing", other); !errors.Is(got, other) || !strings.Contains(got.Error(), "doing") {
		t.Errorf("wrap(other) = %v", got)
	}
}

func TestProblem(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		err    error
		status int
		code   apierror.Code
	}{
		{ErrNotFound, http.StatusNotFound, apierror.NotFound},
		{ErrForbidden, http.StatusForbidden, apierror.PermissionDenied},
		{ErrInvalidCursor, http.StatusBadRequest, apierror.InvalidCursor},
		{invalid("name", "bad"), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{ErrMailOff, http.StatusServiceUnavailable, apierror.ProviderNotConfigured},
		{ErrNoSettings, http.StatusConflict, apierror.MailSettingsRequired},
	}
	for _, tt := range tests {
		status, body := problem(ctx, tt.err)
		if status != tt.status || string(body.Code) != string(tt.code) {
			t.Errorf("problem(%v) = %d %s", tt.err, status, body.Code)
		}
	}
	for _, tt := range []struct {
		err  error
		code apierror.DetailCode
	}{
		{invalid("email", "bad"), apierror.DetailInvalid},
		{&InvalidError{Field: "email", Required: true, Message: "email is required."}, apierror.DetailRequired},
	} {
		_, body := problem(ctx, tt.err)
		if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Code != tt.code {
			t.Errorf("problem(%v) details = %+v", tt.err, body.Details)
		}
	}
	if status, _ := problem(ctx, errors.New("boom")); status != 0 {
		t.Errorf("problem(unexpected) = %d", status)
	}
}

func TestSignUpChecksBeforeLookingForTheForm(t *testing.T) {
	// No database: every one of these is refused before one is needed.
	s := NewService(nil, nil, true)
	ok := Request{FirstName: "Léa", Email: "lea.tremblay@example.test", Language: "fr", Consent: true}
	tests := []struct {
		name   string
		change func(*Request)
		field  string
	}{
		{"no consent", func(r *Request) { r.Consent = false }, "consent"},
		{"no language", func(r *Request) { r.Language = "" }, "language"},
		{"bad address", func(r *Request) { r.Email = "nope" }, "email"},
		{"no name", func(r *Request) { r.FirstName = "" }, "first_name"},
	}
	for _, tt := range tests {
		r := ok
		tt.change(&r)
		err := s.SignUp(context.Background(), "abcdefghjkmn", r)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("%s: error = %v, want field %s", tt.name, err, tt.field)
		}
	}
	// A filled-in hidden field is accepted and dropped.
	r := ok
	r.Website = "https://spam.example.test"
	if err := s.SignUp(context.Background(), "abcdefghjkmn", r); err != nil {
		t.Errorf("honeypot: error = %v", err)
	}
	// Without email, nothing is accepted.
	if err := NewService(nil, nil, false).SignUp(context.Background(), "abcdefghjkmn", ok); !errors.Is(err, ErrMailOff) {
		t.Errorf("mail off: error = %v", err)
	}
}
