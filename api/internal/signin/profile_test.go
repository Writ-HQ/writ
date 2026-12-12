package signin

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// fakeProfiles keeps the names and the address changes that succeeded.
// Fictional data only.
type fakeProfiles struct {
	names   []string
	changes []string
}

func (f *fakeProfiles) Rename(_ context.Context, _ uuid.UUID, name string) error {
	f.names = append(f.names, name)
	return nil
}

func (f *fakeProfiles) ChangeEmail(_ context.Context, _ uuid.UUID, email, language string, change func() error) error {
	if err := change(); err != nil {
		return err
	}
	f.changes = append(f.changes, email+" "+language)
	return nil
}

func profileHarness(t *testing.T) (*harness, *fakeSignUps, *fakeProfiles) {
	h, ups := signUpHarness(t)
	p := &fakeProfiles{}
	h.s.profiles = p
	h.z.users[withApp].given, h.z.users[withApp].family = "Sam", "Example"
	return h, ups, p
}

func TestRename(t *testing.T) {
	h, _, p := profileHarness(t)
	ctx := context.Background()
	who := h.account(withApp)

	got, err := h.s.Rename(ctx, who, "  Samira ", "Fictive")
	if err != nil || got.GivenName != "Samira" || got.FamilyName != "Fictive" || got.Email != withApp {
		t.Fatalf("rename = %+v, %v", got, err)
	}
	if len(p.names) != 1 || p.names[0] != "Samira Fictive" {
		t.Fatalf("Writ's copy = %v", p.names)
	}

	for _, names := range [][2]string{{"", "Fictive"}, {"Samira", " "}, {strings.Repeat("a", 101), "Fictive"}, {"Sam\nira", "Fictive"}} {
		_, err := h.s.Rename(ctx, who, names[0], names[1])
		wantErr(t, err, ErrInvalid)
	}
	_, err = h.s.Rename(ctx, Account{}, "Samira", "Fictive")
	wantErr(t, err, ErrInvalid)

	h.s.profiles = nil
	_, err = h.s.Rename(ctx, who, "Samira", "Fictive")
	wantErr(t, err, ErrUnavailable)
}

func TestEmailChange(t *testing.T) {
	h, ups, p := profileHarness(t)
	ctx := context.Background()
	who := h.account(withApp)
	confirmed := h.confirmed()

	state, err := h.s.StartEmailChange(ctx, who, confirmed, " sam.new@example.org ", "fr")
	if err != nil || state == "" {
		t.Fatalf("start = %q, %v", state, err)
	}
	sent := ups.last
	if sent.For != who.Subject || sent.Email != "sam.new@example.org" || sent.Existing || len(sent.Code) != 6 {
		t.Fatalf("kept = %+v", sent.SignUp)
	}
	if h.slept == 0 {
		t.Fatal("answered as fast as Zitadel")
	}
	// Nothing changes before the code.
	if len(p.changes) != 0 || len(h.z.users[withApp].updates) != 0 {
		t.Fatal("changed before the code")
	}

	wantErr(t, h.s.FinishEmailChange(ctx, who, state, "000000"), ErrCode)
	wantErr(t, h.s.FinishEmailChange(ctx, h.account(pwOnly), state, sent.Code), ErrExpired)
	if err := h.s.FinishEmailChange(ctx, who, state, sent.Code); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if len(p.changes) != 1 || p.changes[0] != "sam.new@example.org fr" {
		t.Fatalf("recorded = %v", p.changes)
	}
	// The login name was the old address, so it follows.
	if _, ok := h.z.users["sam.new@example.org"]; !ok {
		t.Fatal("the login name did not follow the address")
	}
	if _, ok := h.z.users[withApp]; ok {
		t.Fatal("the old address still signs in")
	}
	got, _ := h.s.MyProfile(ctx, who)
	if got.Email != "sam.new@example.org" {
		t.Fatalf("profile = %+v", got)
	}
	// Used: not again.
	wantErr(t, h.s.FinishEmailChange(ctx, who, state, sent.Code), ErrExpired)
}

func TestEmailChangeLoginNameStays(t *testing.T) {
	h, ups, _ := profileHarness(t)
	ctx := context.Background()
	h.z.users[withApp].email = "sam.other@example.org" // a login name that is not the address
	who := h.account(withApp)
	state, err := h.s.StartEmailChange(ctx, who, h.confirmed(), "sam.new@example.org", "en")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.FinishEmailChange(ctx, who, state, ups.last.Code); err != nil {
		t.Fatal(err)
	}
	if u := h.z.users[withApp]; u == nil || u.updates[0].Username != "" || u.email != "sam.new@example.org" {
		t.Fatalf("user = %+v", u)
	}
}

func TestEmailChangeRefused(t *testing.T) {
	h, ups, p := profileHarness(t)
	ctx := context.Background()
	who := h.account(withApp)
	confirmed := h.confirmed()

	// Not confirmed: the start of a confirmation is not enough.
	first, _ := h.confirm(withApp, "", Confirmation{})
	_, err := h.s.StartEmailChange(ctx, who, first.State, "sam.new@example.org", "en")
	wantErr(t, err, ErrInvalid)
	_, err = h.s.StartEmailChange(ctx, h.account(pwOnly), confirmed, "sam.new@example.org", "en")
	wantErr(t, err, ErrExpired)
	// Not an address, the same address, or no language.
	for _, c := range [][2]string{{"not an address", "en"}, {"Sam <sam.new@example.org>", "en"}, {"sam.new@example.org", "de"}} {
		_, err := h.s.StartEmailChange(ctx, who, confirmed, c[0], c[1])
		wantErr(t, err, ErrInvalid)
	}
	_, err = h.s.StartEmailChange(ctx, who, confirmed, strings.ToUpper(withApp), "en")
	wantErr(t, err, ErrInvalid)

	// An address with an account: the same answer, and no code works.
	state, err := h.s.StartEmailChange(ctx, who, confirmed, pwOnly, "en")
	if err != nil || state == "" {
		t.Fatalf("taken = %q, %v", state, err)
	}
	if !ups.last.Existing || ups.last.Code != "" {
		t.Fatalf("kept = %+v", ups.last.SignUp)
	}
	wantErr(t, h.s.FinishEmailChange(ctx, who, state, "123456"), ErrCode)

	// Taken between the code and its use.
	state, _ = h.s.StartEmailChange(ctx, who, confirmed, "sam.late@example.org", "en")
	code := ups.last.Code
	h.z.users["sam.late@example.org"] = &fakeUser{id: "u-9"}
	wantErr(t, h.s.FinishEmailChange(ctx, who, state, code), ErrExpired)
	if len(p.changes) != 0 {
		t.Fatalf("recorded = %v", p.changes)
	}

	// No email here.
	h.s.signUps = nil
	_, err = h.s.StartEmailChange(ctx, who, confirmed, "sam.new@example.org", "en")
	wantErr(t, err, ErrNoMail)
}

func TestEmailChangeNotices(t *testing.T) {
	code := emailChangeNotice(SignUp{NewAccount: NewAccount{Email: "sam.new@example.org", Language: "fr"}, Code: "246810", For: "u-2"})
	if code.To != "sam.new@example.org" || !strings.Contains(strings.Join(code.Words["fr"].Paragraphs, " "), "246810") {
		t.Fatalf("code = %+v", code)
	}
	taken := signUpNotice(SignUp{NewAccount: NewAccount{Email: "pat@example.org", Language: "en"}, Existing: true, For: "u-2"})
	if taken.Words["en"].Subject != addressTakenWords["en"].Subject {
		t.Fatalf("taken = %+v", taken)
	}
	for _, w := range []map[string]string{
		{"en": emailChangedWords["en"].Subject, "fr": emailChangedWords["fr"].Subject},
		{"en": addressTakenWords["en"].Subject, "fr": addressTakenWords["fr"].Subject},
	} {
		if w["en"] == "" || w["fr"] == "" || w["en"] == w["fr"] {
			t.Fatalf("words = %v", w)
		}
	}
}

func TestProfileHandler(t *testing.T) {
	hs, ups, _ := profileHarness(t)
	h := NewHandler(hs.s, clientKey).WithRecorder(&recorder{})
	who := hs.account(withApp)
	ctx := auth.ContextWithUser(context.Background(), auth.User{ID: who.ID, Subject: who.Subject})

	got, err := h.GetMyProfile(ctx, oapi.GetMyProfileRequestObject{})
	if p, ok := got.(oapi.GetMyProfile200JSONResponse); !ok || p.GivenName != "Sam" || p.Email != withApp {
		t.Fatalf("profile = %#v, %v", got, err)
	}
	renamed, _ := h.UpdateMyProfile(ctx, oapi.UpdateMyProfileRequestObject{Body: &oapi.UpdateMyProfileJSONRequestBody{GivenName: "Samira", FamilyName: "Fictive"}})
	if p, ok := renamed.(oapi.UpdateMyProfile200JSONResponse); !ok || p.GivenName != "Samira" {
		t.Fatalf("renamed = %#v", renamed)
	}
	bad, _ := h.UpdateMyProfile(ctx, oapi.UpdateMyProfileRequestObject{Body: &oapi.UpdateMyProfileJSONRequestBody{GivenName: "", FamilyName: "Fictive"}})
	if r, ok := bad.(oapi.UpdateMyProfile422JSONResponse); !ok || r.Code != apierror.ValidationFailed {
		t.Fatalf("bad = %#v", bad)
	}

	started, _ := h.StartEmailChange(ctx, oapi.StartEmailChangeRequestObject{Body: &oapi.StartEmailChangeJSONRequestBody{State: hs.confirmed(), Email: "sam.new@example.org", Language: "en"}})
	s, ok := started.(oapi.StartEmailChange200JSONResponse)
	if !ok || s.State == "" {
		t.Fatalf("start = %#v", started)
	}
	wrong, _ := h.FinishEmailChange(ctx, oapi.FinishEmailChangeRequestObject{Body: &oapi.FinishEmailChangeJSONRequestBody{State: s.State, Code: "000000"}})
	if r, ok := wrong.(oapi.FinishEmailChange400JSONResponse); !ok || r.Code != apierror.WrongCode {
		t.Fatalf("wrong = %#v", wrong)
	}
	done, _ := h.FinishEmailChange(ctx, oapi.FinishEmailChangeRequestObject{Body: &oapi.FinishEmailChangeJSONRequestBody{State: s.State, Code: ups.last.Code}})
	if _, ok := done.(oapi.FinishEmailChange204Response); !ok {
		t.Fatalf("done = %#v", done)
	}
	expired, _ := h.StartEmailChange(ctx, oapi.StartEmailChangeRequestObject{Body: &oapi.StartEmailChangeJSONRequestBody{State: "nope", Email: "sam.x@example.org", Language: "en"}})
	if r, ok := expired.(oapi.StartEmailChange400JSONResponse); !ok || r.Code != apierror.SignInExpired {
		t.Fatalf("expired = %#v", expired)
	}

	off, _ := (*Handler)(nil).GetMyProfile(ctx, oapi.GetMyProfileRequestObject{})
	if r, ok := off.(oapi.GetMyProfile503JSONResponse); !ok || r.Code != apierror.ProviderNotConfigured {
		t.Fatalf("off = %#v", off)
	}
}

func TestEmailChangedWorker(t *testing.T) {
	key := make([]byte, 32) //nolint:gosec // a fictional key
	sealer, err := newSealer(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealer.sealBytes([]byte(pwOnly), oldAddressAAD)
	if err != nil {
		t.Fatal(err)
	}
	box := &outbox{}
	w, err := NewEmailChangedWorker(messaging.Mailer{Sender: box, From: "mail@example.org", WebURL: "https://app.example.org"}, key)
	if err != nil {
		t.Fatal(err)
	}
	work := func(sealed string) error {
		return w.Work(context.Background(), &river.Job[EmailChangedArgs]{Args: EmailChangedArgs{UserID: uuid.New(), Language: "fr", Sealed: sealed}})
	}
	if err := work(sealed); err != nil {
		t.Fatal(err)
	}
	if e := box.sent[0]; e.To != pwOnly || !strings.HasPrefix(e.Subject, "Votre adresse courriel Writ") {
		t.Fatalf("email = %+v", e)
	}
	// A link token is not an address.
	link, _ := sealer.sealLink("a-token")
	if err := work(link); err == nil || len(box.sent) != 1 {
		t.Fatalf("opened a link: %v", err)
	}
	keyless, _ := NewEmailChangedWorker(messaging.Mailer{}, nil)
	if err := keyless.Work(context.Background(), &river.Job[EmailChangedArgs]{}); err == nil {
		t.Fatal("worked without a key")
	}
}
