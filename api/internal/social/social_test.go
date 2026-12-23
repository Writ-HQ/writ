package social

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func testSealer(t *testing.T, fill byte) *Sealer {
	t.Helper()
	s, err := NewSealer(bytes.Repeat([]byte{fill}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSealerOpensOnlyForTheSameAccount(t *testing.T) {
	s := testSealer(t, 1)
	tenant := uuid.New()
	sealed, err := s.Seal("page-token", tenant, Facebook, "1001")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("page-token")) {
		t.Fatal("the sealed token holds the token")
	}
	if got, err := s.Open(sealed, tenant, Facebook, "1001"); err != nil || got != "page-token" {
		t.Fatalf("Open() = %q, %v", got, err)
	}
	again, _ := s.Seal("page-token", tenant, Facebook, "1001")
	if bytes.Equal(sealed, again) {
		t.Error("sealing twice gave the same bytes")
	}
	for name, open := range map[string]func() (string, error){
		"another tenant":   func() (string, error) { return s.Open(sealed, uuid.New(), Facebook, "1001") },
		"another platform": func() (string, error) { return s.Open(sealed, tenant, Instagram, "1001") },
		"another account":  func() (string, error) { return s.Open(sealed, tenant, Facebook, "1002") },
		"another key":      func() (string, error) { return testSealer(t, 2).Open(sealed, tenant, Facebook, "1001") },
		"too short":        func() (string, error) { return s.Open(sealed[:5], tenant, Facebook, "1001") },
		"another version": func() (string, error) {
			changed := bytes.Clone(sealed)
			changed[0] = 9
			return s.Open(changed, tenant, Facebook, "1001")
		},
	} {
		if got, err := open(); err == nil || got != "" {
			t.Errorf("%s: Open() = %q, %v; want an error", name, got, err)
		}
	}
	if _, err := NewSealer([]byte("short")); err == nil {
		t.Error("NewSealer accepted a short key")
	}
}

func TestSetup(t *testing.T) {
	const key = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=" //nolint:gosec // fictional
	meta, sealer, err := Setup(Settings{})
	if meta != nil || sealer != nil || err != nil || Mode(meta) != "off" {
		t.Errorf("Setup with nothing = %v, %v, %v; want all off", meta, sealer, err)
	}
	meta, sealer, err = Setup(Settings{Dir: "/tmp/x", TokenKey: key})
	if err != nil || sealer == nil {
		t.Fatalf("Setup() = %v, %v", sealer, err)
	}
	if s, ok := meta.(StandIn); !ok || s.Dir != "/tmp/x" || Mode(meta) != "stand-in" {
		t.Errorf("Setup() Meta = %#v", meta)
	}
	meta, sealer, err = Setup(Settings{AppID: "1234567890", AppSecret: "not-a-real-secret", TokenKey: key}) //nolint:gosec // fictional
	if err != nil || sealer == nil {
		t.Fatalf("Setup(Graph) = %v, %v", sealer, err)
	}
	if g, ok := meta.(*Graph); !ok || g.AppID != "1234567890" || g.Version != DefaultGraphVersion || Mode(meta) != "graph" {
		t.Errorf("Setup(Graph) Meta = %#v", meta)
	}
	meta, _, _ = Setup(Settings{AppID: "1234567890", AppSecret: "s", TokenKey: key, GraphVersion: "v26.0"})
	if g, ok := meta.(*Graph); !ok || g.Version != "v26.0" {
		t.Errorf("Setup(Graph, v26.0) Meta = %#v", meta)
	}
	// Half set up is refused, naming what is missing and never a secret.
	for name, s := range map[string]Settings{
		"a short key":       {Dir: t.TempDir(), TokenKey: "c2hvcnQ="}, //nolint:gosec // fictional
		"no key":            {Dir: t.TempDir()},
		"both":              {Dir: "/tmp/x", AppID: "1234567890", AppSecret: "s", TokenKey: key},
		"no secret":         {AppID: "1234567890", TokenKey: key},
		"no key with app":   {AppID: "1234567890", AppSecret: "s"},
		"an app id that is": {AppID: "my-app", AppSecret: "s", TokenKey: key},
		"a bad version":     {AppID: "1234567890", AppSecret: "s", TokenKey: key, GraphVersion: "27"},
		"a bad version off": {GraphVersion: "latest"},
	} {
		meta, sealer, err := Setup(s)
		if err == nil || meta != nil || sealer != nil {
			t.Errorf("%s: Setup() = %v, %v, %v; want an error", name, meta, sealer, err)
			continue
		}
		if strings.Contains(err.Error(), key) {
			t.Errorf("%s: the error repeats the key", name)
		}
	}
}

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestValidSignature(t *testing.T) {
	body := []byte(`{"object":"page"}`)
	good := sign(body, "app-secret")
	if !validSignature(body, good, "app-secret") {
		t.Error("a good signature was refused")
	}
	for name, sig := range map[string]string{
		"empty":          "",
		"no prefix":      strings.TrimPrefix(good, "sha256="),
		"sha1":           "sha1=" + strings.TrimPrefix(good, "sha256="),
		"not hex":        "sha256=zz",
		"another secret": sign(body, "other-secret"),
		"another body":   sign([]byte(`{"object":"instagram"}`), "app-secret"),
		"cut short":      good[:len(good)-2],
	} {
		if validSignature(body, sig, "app-secret") {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestVerify(t *testing.T) {
	s := NewService(nil, nil, Options{AppSecret: "app-secret", VerifyToken: "the-verify-token"})
	if got, err := s.Verify("subscribe", "the-verify-token", "1158201444"); err != nil || got != "1158201444" {
		t.Errorf("Verify() = %q, %v", got, err)
	}
	for _, c := range [][2]string{{"subscribe", "wrong"}, {"unsubscribe", "the-verify-token"}, {"", ""}} {
		if _, err := s.Verify(c[0], c[1], "1"); !errors.Is(err, ErrBadSignature) {
			t.Errorf("Verify(%q, %q) error = %v, want ErrBadSignature", c[0], c[1], err)
		}
	}
	off := NewService(nil, nil, Options{})
	if _, err := off.Verify("subscribe", "", "1"); !errors.Is(err, ErrWebhookOff) {
		t.Errorf("Verify() with no settings error = %v, want ErrWebhookOff", err)
	}
}

// Receive refuses before it touches the database: these run with none.
func TestReceiveRefusesBeforeReading(t *testing.T) {
	body := []byte(`{"object":"page","entry":[]}`)
	off := NewService(nil, nil, Options{})
	if err := off.Receive(context.Background(), body, sign(body, "app-secret")); !errors.Is(err, ErrWebhookOff) {
		t.Errorf("Receive() with no settings error = %v, want ErrWebhookOff", err)
	}
	s := NewService(nil, nil, Options{AppSecret: "app-secret", VerifyToken: "the-verify-token"})
	if err := s.Receive(context.Background(), body, sign(body, "other")); !errors.Is(err, ErrBadSignature) {
		t.Errorf("Receive() badly signed error = %v, want ErrBadSignature", err)
	}
	bad := []byte(`{"object":"page","entry":"no"}`)
	var invalidErr *InvalidError
	if err := s.Receive(context.Background(), bad, sign(bad, "app-secret")); !errors.As(err, &invalidErr) {
		t.Errorf("Receive() of a body not shaped like a webhook error = %v, want InvalidError", err)
	}
	// Anything but messages, and messages for no account, need nothing.
	for _, b := range []string{
		`{"object":"user","entry":[{"id":"1","messaging":[{}]}]}`,
		`{"object":"page","entry":[{"id":"not-a-number","messaging":[{}]}]}`,
		`{"object":"page","entry":[{"id":"1001","changes":[{}]}]}`,
	} {
		if err := s.Receive(context.Background(), []byte(b), sign([]byte(b), "app-secret")); err != nil {
			t.Errorf("Receive(%s) error = %v", b, err)
		}
	}
}

func TestCleanText(t *testing.T) {
	if cleanText("") != nil || cleanText("  \n ") != nil {
		t.Error("blank text should be nil")
	}
	if got := cleanText("a\x00b"); got == nil || *got != "ab" {
		t.Errorf("cleanText with NUL = %v", got)
	}
	if got := cleanText("bad \xff byte"); got == nil || *got != "bad � byte" {
		t.Errorf("cleanText with a bad byte = %q", *got)
	}
	long := strings.Repeat("é", maxTextRunes+5)
	if got := cleanText(long); got == nil || len([]rune(*got)) != maxTextRunes {
		t.Error("long text was not cut to the limit")
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"  Alex   Tremblay ": "Alex Tremblay",
		"Line\nbreak":        "Line break",
		"\x00\t":             "",
		"bad\xffbyte":        "badbyte",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cleanName(strings.Repeat("a", maxNameRunes+10)); len(got) != maxNameRunes {
		t.Errorf("a long name was not cut: %d", len(got))
	}
}

func TestValidMetaID(t *testing.T) {
	for id, want := range map[string]bool{
		"1": true, "17841400000000000": true, "": false, "12a": false, "-1": false,
		strings.Repeat("1", 30): true, strings.Repeat("1", 31): false,
	} {
		if got := validMetaID(id); got != want {
			t.Errorf("validMetaID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestAttachmentKinds(t *testing.T) {
	kinds := []string{"image", "Video!", "audio", "", "story_mention"}
	got := attachmentKinds(len(kinds), func(i int) string { return kinds[i] })
	want := []string{"image", "file", "audio", "file", "story_mention"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("attachmentKinds() = %v, want %v", got, want)
	}
	many := attachmentKinds(50, func(int) string { return "image" })
	if len(many) != maxAttachments {
		t.Errorf("kept %d attachments, want %d", len(many), maxAttachments)
	}
}

func TestUsableGrants(t *testing.T) {
	got := usableGrants([]Grant{
		{Platform: Facebook, ExternalID: "1001", Name: " A  Page ", Token: "t"},
		{Platform: Facebook, ExternalID: "1001", Name: "Again", Token: "t"},
		{Platform: Instagram, ExternalID: "1001", Name: "", Token: "t"},
		{Platform: "tiktok", ExternalID: "1002", Name: "x", Token: "t"},
		{Platform: Facebook, ExternalID: "x", Name: "x", Token: "t"},
		{Platform: Facebook, ExternalID: "1003", Name: "No token"},
		{Platform: Facebook, ExternalID: "1004", Name: "A Page that claims a Page", Token: "t", PageID: "1001"},
		{Platform: Instagram, ExternalID: "1005", Name: "linked", Token: "t", PageID: "1004"},
		{Platform: Instagram, ExternalID: "1006", Name: "badly linked", Token: "t", PageID: "../x"},
	})
	if len(got) != 5 || got[0].Name != "A Page" || got[1].Platform != Instagram || got[1].Name != "1001" {
		t.Fatalf("usableGrants() = %+v", got)
	}
	if got[2].PageID != "" || got[3].PageID != "1004" || got[4].PageID != "" {
		t.Errorf("usableGrants() linked Pages = %q, %q, %q", got[2].PageID, got[3].PageID, got[4].PageID)
	}
}

func TestCheckConnect(t *testing.T) {
	if err := checkConnect("a-code", "https://app.example.org/en/settings/social"); err != nil {
		t.Errorf("a good request: %v", err)
	}
	for _, c := range []struct{ code, redirect, field string }{
		{"", "https://app.example.org/", "code"},
		{strings.Repeat("c", 2001), "https://app.example.org/", "code"},
		{"a-code", "", "redirect_uri"},
		{"a-code", "ftp://app.example.org/", "redirect_uri"},
		{"a-code", "/relative", "redirect_uri"},
	} {
		var invalidErr *InvalidError
		if err := checkConnect(c.code, c.redirect); !errors.As(err, &invalidErr) || invalidErr.Field != c.field {
			t.Errorf("checkConnect(%.10q, %q) error = %v, want one about %s", c.code, c.redirect, err, c.field)
		}
	}
}

func TestCheckReply(t *testing.T) {
	if err := checkReply("Thanks for writing.\nWe will call you."); err != nil {
		t.Errorf("a good reply: %v", err)
	}
	if err := checkReply(strings.Repeat("é", MaxReplyRunes)); err != nil {
		t.Errorf("a reply at the limit: %v", err)
	}
	for _, text := range []string{"", "   ", strings.Repeat("a", MaxReplyRunes+1), "a\x00b", "bad \xff"} {
		var invalidErr *InvalidError
		if err := checkReply(text); !errors.As(err, &invalidErr) || invalidErr.Field != "text" {
			t.Errorf("checkReply(%.12q) error = %v", text, err)
		}
	}
}

func TestReplyWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-23 * time.Hour)
	old := now.Add(-25 * time.Hour)
	if !windowOpen(&recent, now) || windowOpen(&old, now) || windowOpen(nil, now) {
		t.Error("windowOpen is wrong")
	}
	if got := replyUntil(&recent); got == nil || !got.Equal(recent.Add(24*time.Hour)) {
		t.Errorf("replyUntil() = %v", got)
	}
	if replyUntil(nil) != nil {
		t.Error("replyUntil(nil) should be nil")
	}
}

func TestStandIn(t *testing.T) {
	dir := t.TempDir()
	s := StandIn{Dir: filepath.Join(dir, "social")}
	ctx := context.Background()
	a, err := s.Connect(ctx, "code-one", "https://app.example.org/", false)
	if err != nil || len(a) != 2 || a[0].Platform != Facebook || a[1].Platform != Instagram {
		t.Fatalf("Connect() = %+v, %v", a, err)
	}
	for _, g := range a {
		if !validMetaID(g.ExternalID) || g.Token == "" || g.Name == "" {
			t.Errorf("a grant Writ cannot use: %+v", g)
		}
	}
	if a[0].PageID != "" || a[1].PageID != a[0].ExternalID {
		t.Errorf("the Instagram account should be linked to the Page: %+v", a)
	}
	if err := s.Unsubscribe(ctx, a[0].ExternalID); err != nil {
		t.Errorf("Unsubscribe() error = %v", err)
	}
	again, _ := s.Connect(ctx, "code-one", "", false)
	other, _ := s.Connect(ctx, "code-two", "", false)
	if again[0].ExternalID != a[0].ExternalID || other[0].ExternalID == a[0].ExternalID {
		t.Error("the same code should give the same Page, and another code another")
	}
	if page, err := s.Connect(ctx, "code-one", "", true); err != nil || len(page) != 1 || page[0] != a[0] {
		t.Errorf("Connect(facebookOnly) = %+v, %v, want only %+v", page, err, a[0])
	}
	if _, err := s.Connect(ctx, "rejected", "", false); !errors.Is(err, ErrRejected) {
		t.Errorf("Connect(rejected) error = %v", err)
	}

	to := Recipient{Platform: Facebook, AccountID: a[0].ExternalID, ParticipantID: "2001", Token: a[0].Token}
	id, err := s.Send(ctx, to, "Thanks for writing.")
	if err != nil || !strings.HasPrefix(id, "m_standin_") {
		t.Fatalf("Send() = %q, %v", id, err)
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("Send() wrote %d files", len(files))
	}
	raw, _ := os.ReadFile(files[0])
	var written standInMessage
	if err := json.Unmarshal(raw, &written); err != nil || written.ID != id || written.Text != "Thanks for writing." ||
		written.Recipient != "2001" {
		t.Errorf("the file holds %s", raw)
	}
	if bytes.Contains(raw, []byte(a[0].Token)) {
		t.Error("the file holds the token")
	}
	if _, err := s.Send(ctx, to, "rejected"); !errors.Is(err, ErrRejected) {
		t.Errorf("Send(rejected) error = %v", err)
	}
	if name, err := s.Profile(ctx, to); name != "" || err != nil {
		t.Errorf("Profile() = %q, %v", name, err)
	}
}

func TestDecodeCursor(t *testing.T) {
	id := uuid.New()
	got, err := decodeCursor(encodeCursor(id))
	if err != nil || !got.Valid || got.UUID != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if got, err := decodeCursor(""); err != nil || got.Valid {
		t.Errorf("empty = %v, %v", got, err)
	}
	for _, c := range []string{"%%", "AAAA", encodeCursor(uuid.Nil), encodeKeyedCursor(id, nil)} {
		if _, err := decodeCursor(c); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) error = %v", c, err)
		}
	}
}

func TestDecodeKeyedCursor(t *testing.T) {
	id := uuid.New()
	at := time.Date(2026, 12, 3, 14, 30, 15, 123456000, time.FixedZone("EST", -5*3600))
	got, err := decodeKeyedCursor(encodeKeyedCursor(id, &at))
	if err != nil || !got.ID.Valid || got.ID.UUID != id || got.At == nil || !got.At.Equal(at) {
		t.Errorf("round trip = %+v, %v", got, err)
	}
	// No time (a post sent as soon as it is approved) is kept apart from
	// every time.
	got, err = decodeKeyedCursor(encodeKeyedCursor(id, nil))
	if err != nil || got.ID.UUID != id || got.At != nil {
		t.Errorf("no time = %+v, %v", got, err)
	}
	epoch := time.Unix(0, 0)
	if got, err := decodeKeyedCursor(encodeKeyedCursor(id, &epoch)); err != nil || got.At == nil || !got.At.Equal(epoch) {
		t.Errorf("epoch = %+v, %v", got, err)
	}
	if got, err := decodeKeyedCursor(""); err != nil || got.ID.Valid || got.At != nil {
		t.Errorf("empty = %+v, %v", got, err)
	}
	// An id-only cursor (from order=newest, or from before keyed cursors)
	// is refused, as are a nil id and a time no row can have.
	far := time.Date(20000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []string{"%%", "AAAA", encodeCursor(id), encodeKeyedCursor(uuid.Nil, &at), encodeKeyedCursor(id, &far)} {
		if _, err := decodeKeyedCursor(c); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeKeyedCursor(%q) error = %v", c, err)
		}
	}
	// Opaque: the id and the time, nothing else.
	if c := encodeKeyedCursor(id, &at); len(c) != 32 {
		t.Errorf("keyed cursor %q is %d characters", c, len(c))
	}
}

func TestProblem(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		err    error
		status int
		code   apierror.Code
	}{
		{ErrNotFound, http.StatusNotFound, apierror.NotFound},
		{ErrForbidden, http.StatusForbidden, apierror.PermissionDenied},
		{ErrInvalidCursor, http.StatusBadRequest, apierror.InvalidCursor},
		{invalid("text", "x"), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{ErrOff, http.StatusServiceUnavailable, apierror.ProviderNotConfigured},
		{wrap("connecting", errors.Join(ErrMetaUnavailable, errors.New("x"))), http.StatusServiceUnavailable, apierror.ServiceUnavailable},
		{ErrDisconnected, http.StatusConflict, apierror.Conflict},
		{ErrWindowClosed, http.StatusConflict, apierror.ReplyWindowClosed},
		{ErrCommentUnavailable, http.StatusConflict, apierror.CommentUnavailable},
		{ErrWebhookOff, http.StatusServiceUnavailable, apierror.ProviderNotConfigured},
		{ErrBadSignature, http.StatusForbidden, apierror.PermissionDenied},
	} {
		status, body := problem(ctx, c.err)
		if status != c.status || body.Code != c.code {
			t.Errorf("problem(%v) = %d %s, want %d %s", c.err, status, body.Code, c.status, c.code)
		}
	}
	if status, _ := problem(ctx, errors.New("boom")); status != 0 {
		t.Errorf("an unexpected error got %d", status)
	}
	var invalidErr *InvalidError
	required := &InvalidError{Field: "code", Required: true, Message: "code is required."}
	if _, body := problem(ctx, required); body.Details == nil || (*body.Details)[0].Code != apierror.DetailRequired {
		t.Errorf("a missing field: %+v", body)
	}
	if !errors.As(wrap("x", required), &invalidErr) {
		t.Error("wrap hid an InvalidError")
	}
}

// The service refuses roles without the permission, and work Meta is
// needed for when it is off, before it touches the database.
func TestServiceRefusesBeforeReading(t *testing.T) {
	ctx := context.Background()
	user := auth.User{ID: uuid.New()}
	volunteer := tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleVolunteer}
	staff := tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleStaff}
	admin := tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleAdmin}
	s := NewService(nil, nil, Options{})
	checks := map[string]error{}
	_, _, checks["volunteer lists accounts"] = s.ListAccounts(ctx, user, volunteer, "", 0)
	_, _, checks["volunteer lists the inbox"] = s.ListThreads(ctx, user, volunteer, ThreadFilter{}, "", 0)
	_, checks["volunteer reads a conversation"] = s.GetThread(ctx, user, volunteer, uuid.New())
	_, _, checks["volunteer reads messages"] = s.ListMessages(ctx, user, volunteer, uuid.New(), "", 0)
	_, checks["volunteer replies"] = s.Reply(ctx, user, volunteer, uuid.New(), "Hi")
	_, checks["volunteer changes a conversation"] = s.UpdateThread(ctx, user, volunteer, uuid.New(), ThreadPatch{})
	_, checks["staff connects"] = s.Connect(ctx, user, staff, "c", "https://app.example.org/", false)
	checks["staff disconnects"] = s.Disconnect(ctx, user, staff, uuid.New())
	checks["staff deletes a conversation"] = s.DeleteThread(ctx, user, staff, uuid.New())
	for name, err := range checks {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: error = %v, want ErrForbidden", name, err)
		}
	}
	if _, err := s.Connect(ctx, user, admin, "c", "https://app.example.org/", false); !errors.Is(err, ErrOff) {
		t.Errorf("Connect() with Meta off error = %v, want ErrOff", err)
	}
	if _, err := s.Reply(ctx, user, staff, uuid.New(), "Hi"); !errors.Is(err, ErrOff) {
		t.Errorf("Reply() with Meta off error = %v, want ErrOff", err)
	}
	on := NewService(nil, nil, Options{Meta: StandIn{Dir: t.TempDir()}, Sealer: testSealer(t, 1)})
	var invalidErr *InvalidError
	if _, err := on.Connect(ctx, user, admin, "rejected", "https://app.example.org/", false); !errors.As(err, &invalidErr) || invalidErr.Field != "code" {
		t.Errorf("Connect() with a code Meta refuses error = %v", err)
	}
	if _, err := on.Reply(ctx, user, staff, uuid.New(), " "); !errors.As(err, &invalidErr) {
		t.Errorf("Reply() with no text error = %v", err)
	}
	bad := ThreadStatus("archived")
	if _, _, err := on.ListThreads(ctx, user, staff, ThreadFilter{Status: &bad}, "", 0); !errors.As(err, &invalidErr) {
		t.Errorf("ListThreads() with a bad status error = %v", err)
	}
	id := uuid.New()
	if _, err := on.UpdateThread(ctx, user, staff, uuid.New(), ThreadPatch{PersonID: &id, ClearPerson: true}); !errors.As(err, &invalidErr) {
		t.Errorf("UpdateThread() linking and unlinking error = %v", err)
	}
}
