package signin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

const newcomer = "new.person@example.org"

type fakeSignUp struct {
	SignUp
	tries    int
	verified bool
	done     bool
}

// fakeSignUps keeps sign-ups in memory, as *SignUpStore does in the
// database (tested in internal/e2e).
type fakeSignUps struct {
	rows map[uuid.UUID]*fakeSignUp
	last *fakeSignUp
}

func (f *fakeSignUps) Start(_ context.Context, s SignUp, _ time.Time) (uuid.UUID, error) {
	id := uuid.New()
	f.last = &fakeSignUp{SignUp: s}
	f.rows[id] = f.last
	return id, nil
}

func (f *fakeSignUps) Try(_ context.Context, id uuid.UUID, code string) (bool, error) {
	r := f.rows[id]
	if r == nil || r.done || r.verified || r.tries == 5 {
		return false, ErrExpired
	}
	r.tries++
	r.verified = !r.Existing && r.Code == code
	return r.verified, nil
}

func (f *fakeSignUps) Verified(_ context.Context, id uuid.UUID) (SignUp, error) {
	if r := f.rows[id]; r != nil && r.verified && !r.done {
		return r.SignUp, nil
	}
	return SignUp{}, ErrExpired
}

func (f *fakeSignUps) Finish(_ context.Context, id uuid.UUID) error {
	f.rows[id].done = true
	return nil
}

func signUpHarness(t *testing.T) (*harness, *fakeSignUps) {
	h, f := newHarness(t), &fakeSignUps{rows: map[uuid.UUID]*fakeSignUp{}}
	h.s.signUps = f
	h.z.settings.RegisterAllowed = true
	return h, f
}

// testTerms is the date of the legal pages a test's visitor agreed to.
const testTerms = "2026-12-12"

func account(email string) NewAccount {
	return NewAccount{Email: email, GivenName: "Robin", FamilyName: "Example", Language: "fr", Terms: testTerms}
}

func (h *harness) signUp(email string) string {
	h.t.Helper()
	state, err := h.s.StartSignUp(context.Background(), addr, authReq, "", account(email))
	if err != nil {
		h.t.Fatalf("sign up: %v", err)
	}
	return state
}

func TestCreateAnAccount(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	state := h.signUp(" " + newcomer + " ")
	if f.last.Email != newcomer || len(f.last.Code) != 6 || f.last.Existing || f.last.Language != "fr" {
		t.Fatalf("sign-up = %+v", f.last)
	}
	// Nothing exists at Zitadel until the code is right.
	if len(h.z.created) != 0 {
		t.Fatal("created too early")
	}
	_, err := h.s.FinishSignUp(ctx, addr, state, pw)
	wantErr(t, err, ErrInvalid)
	_, _, err = h.s.SignUpCode(ctx, addr, state, "nope")
	wantErr(t, err, ErrCode)

	state, rules, err := h.s.SignUpCode(ctx, addr, state, f.last.Code)
	if err != nil || rules.MinLength != 8 {
		t.Fatalf("code: %+v, %v", rules, err)
	}
	_, err = h.s.FinishSignUp(ctx, addr, state, "short")
	wantErr(t, err, ErrPasswordRules)
	step, err := h.s.FinishSignUp(ctx, addr, state, pw)
	wantNext(t, step, err, NextSetupRequired)
	if len(h.z.created) != 1 || h.z.created[0] != account(newcomer) || !f.last.done {
		t.Fatalf("created = %+v", h.z.created)
	}
	// Force MFA: an emailed code is no second step, so one is added now.
	if h.z.finished != 0 {
		t.Fatal("signed in without a second step")
	}
	setup, err := h.s.StartSetup(ctx, addr, step.State, MethodApp)
	if err != nil {
		t.Fatal(err)
	}
	step, err = h.s.FinishSetup(ctx, addr, setup.State, "246810", nil)
	wantNext(t, step, err, NextDone)

	// The same state makes no second account.
	_, err = h.s.FinishSignUp(ctx, addr, state, pw)
	wantErr(t, err, ErrExpired)
}

func TestSignUpSaysNothingOfAccounts(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	for _, email := range []string{pwOnly, newcomer} {
		h.slept = 0
		state := h.signUp(email)
		if h.slept < resetFloor-100*time.Millisecond {
			t.Errorf("%s: waited %v", email, h.slept)
		}
		for range 5 {
			_, _, err := h.s.SignUpCode(ctx, addr, state, "wrong!")
			wantErr(t, err, ErrCode)
		}
		// Five tries, then not even the right code.
		_, _, err := h.s.SignUpCode(ctx, addr, state, f.last.Code)
		wantErr(t, err, ErrExpired)
	}
	h.signUp(pwOnly)
	if !f.last.Existing || f.last.Code != "" {
		t.Fatalf("an address with an account = %+v", f.last)
	}
}

func TestSignUpRefused(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	state := h.signUp(newcomer)

	// Someone got the account meanwhile.
	verified, _, err := h.s.SignUpCode(ctx, addr, state, f.last.Code)
	if err != nil {
		t.Fatal(err)
	}
	h.z.users[newcomer] = &fakeUser{id: "u-x"}
	_, err = h.s.FinishSignUp(ctx, addr, verified, pw)
	wantErr(t, err, ErrExpired)
	delete(h.z.users, newcomer)

	// Register allowed goes off: at each step that counts.
	h.z.settings.RegisterAllowed = false
	_, err = h.s.FinishSignUp(ctx, addr, verified, pw)
	wantErr(t, err, ErrSignUpClosed)
	_, err = h.s.StartSignUp(ctx, addr, authReq, "", account("other@example.org"))
	wantErr(t, err, ErrSignUpClosed)
	h.z.settings.RegisterAllowed = true
	if len(h.z.created) != 0 {
		t.Fatal("created while closed")
	}

	// Too late.
	h.clock = h.clock.Add(SignUpLifetime)
	_, err = h.s.FinishSignUp(ctx, addr, verified, pw)
	wantErr(t, err, ErrExpired)

	_, err = h.s.StartSignUp(ctx, addr, "ar-gone", "", account(newcomer))
	wantErr(t, err, ErrExpired)
	for name, n := range map[string]NewAccount{
		"no address":       account(""),
		"not an address":   account("robin"),
		"a name with it":   account("Robin<robin@example.org>"),
		"no given name":    {Email: newcomer, GivenName: " ", FamilyName: "E", Language: "en", Terms: testTerms},
		"a line break":     {Email: newcomer, GivenName: "R", FamilyName: "E\nX", Language: "en", Terms: testTerms},
		"a long name":      {Email: newcomer, GivenName: strings.Repeat("r", 101), FamilyName: "E", Language: "en", Terms: testTerms},
		"another language": {Email: newcomer, GivenName: "R", FamilyName: "E", Language: "de", Terms: testTerms},
		"no terms":         {Email: newcomer, GivenName: "R", FamilyName: "E", Language: "en"},
		"terms not a date": {Email: newcomer, GivenName: "R", FamilyName: "E", Language: "en", Terms: "yes"},
	} {
		if _, err := h.s.StartSignUp(ctx, addr, authReq, "", n); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.s.signUps = nil
	_, err = h.s.StartSignUp(ctx, addr, authReq, "", account(newcomer))
	wantErr(t, err, ErrNoMail)
}

func TestSignUpIsLimited(t *testing.T) {
	for _, scope := range []string{"signin_address", "signin_sign_up", "signin_sign_up_address"} {
		h, f := signUpHarness(t)
		h.s.limiter = &limitScope{refuse: scope}
		var limited *LimitedError
		_, err := h.s.StartSignUp(context.Background(), addr, authReq, "", account(newcomer))
		if !errors.As(err, &limited) || f.last != nil {
			t.Errorf("%s: %v", scope, err)
		}
	}
}

func TestReadRequest(t *testing.T) {
	ctx := context.Background()
	h, _ := signUpHarness(t)
	if got, err := h.s.ReadRequest(ctx, addr, authReq); err != nil || got.Create || !got.SignUpOpen {
		t.Fatalf("log in = %+v, %v", got, err)
	}
	h.z.create, h.z.settings.RegisterAllowed = true, false
	if got, err := h.s.ReadRequest(ctx, addr, authReq); err != nil || !got.Create || got.SignUpOpen {
		t.Fatalf("sign up, closed = %+v, %v", got, err)
	}
	_, err := h.s.ReadRequest(ctx, addr, "ar-gone")
	wantErr(t, err, ErrExpired)
}

func TestSignUpHandlers(t *testing.T) {
	ctx := context.Background()
	hs, f := signUpHarness(t)
	h := NewHandler(hs.s, clientKey)
	start := func(key string) oapi.StartSignUpResponseObject {
		got, err := h.StartSignUp(ctx, oapi.StartSignUpRequestObject{
			Params: oapi.StartSignUpParams{WritSignInKey: key},
			Body:   &oapi.SignUpRequest{AuthRequestId: authReq, Email: newcomer, GivenName: "R", FamilyName: "E", Language: "en", TermsVersion: testTerms}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, ok := start("wrong").(oapi.StartSignUp404JSONResponse); !ok {
		t.Fatal("a wrong key was let in")
	}
	hs.z.settings.RegisterAllowed = false
	if got, ok := start(clientKey).(oapi.StartSignUp403JSONResponse); !ok || got.Code != apierror.SignUpClosed {
		t.Fatalf("closed = %#v", got)
	}
	hs.z.settings.RegisterAllowed = true
	started, ok := start(clientKey).(oapi.StartSignUp200JSONResponse)
	if !ok {
		t.Fatal("not started")
	}
	code := func(c string) oapi.CheckSignUpCodeResponseObject {
		got, err := h.CheckSignUpCode(ctx, oapi.CheckSignUpCodeRequestObject{
			Params: oapi.CheckSignUpCodeParams{WritSignInKey: clientKey}, Body: &oapi.SignInCodeRequest{State: started.State, Code: c}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, ok := code("wrong!").(oapi.CheckSignUpCode400JSONResponse); !ok || got.Code != apierror.WrongCode {
		t.Fatalf("a wrong code = %#v", got)
	}
	verified, ok := code(f.last.Code).(oapi.CheckSignUpCode200JSONResponse)
	if !ok || verified.PasswordRules.MinLength != 8 {
		t.Fatalf("the code = %#v", verified)
	}
	finish := func(password string) oapi.FinishSignUpResponseObject {
		got, err := h.FinishSignUp(ctx, oapi.FinishSignUpRequestObject{
			Params: oapi.FinishSignUpParams{WritSignInKey: clientKey}, Body: &oapi.SignInPasswordRequest{State: verified.State, Password: password}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, ok := finish("short").(oapi.FinishSignUp422JSONResponse); !ok || got.Code != apierror.PasswordNotAccepted {
		t.Fatalf("a short password = %#v", got)
	}
	if got, ok := finish(pw).(oapi.FinishSignUp200JSONResponse); !ok || got.Next != "setup_required" {
		t.Fatalf("done = %#v", got)
	}
	var none *Handler
	if got, err := none.ReadSignInRequest(ctx, oapi.ReadSignInRequestRequestObject{Body: &oapi.SignInRequestCheck{}}); err != nil {
		t.Fatal(err)
	} else if _, ok := got.(oapi.ReadSignInRequest503JSONResponse); !ok {
		t.Fatalf("without its own sign-in = %#v", got)
	}
}

func TestRESTSignUp(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("GET /v2/oidc/auth_requests/ar-1", 200, `{"authRequest":{"id":"ar-1","prompt":["PROMPT_CREATE"]}}`)
	if create, err := z.AuthRequest(ctx, "ar-1"); err != nil || !create {
		t.Fatalf("create = %v, %v", create, err)
	}
	s.on("GET /v2/settings/login", 200, `{"settings":{"allowRegister":true}}`)
	if got, err := z.Settings(ctx); err != nil || !got.RegisterAllowed {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	// Zitadel leaves a false out.
	s.on("GET /v2/settings/login", 200, `{"settings":{}}`)
	if got, err := z.Settings(ctx); err != nil || got.RegisterAllowed {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	s.on("GET /v2/users/u-9", 200, `{}`)
	for _, tt := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `{"userId":"u-9"}`, nil},
		{400, `{"message":"Password is too short (COMMA-HuJf6)"}`, ErrPasswordRules},
		{409, `{"message":"User already exists (V3-DKcYh)"}`, ErrUserExists},
		{503, `{}`, ErrUnavailable},
	} {
		s.on("POST /v2/users/human", tt.status, tt.body)
		if id, err := z.CreateUser(ctx, account(newcomer), pw, nil); !errors.Is(err, tt.want) || (tt.want == nil && id != "u-9") {
			t.Errorf("%d = %q, %v", tt.status, id, err)
		}
	}
	// Verified by Writ: Zitadel must not email anyone.
	email, _ := s.bodies["POST /v2/users/human"]["email"].(map[string]any)
	if email["isVerified"] != true || email["email"] != newcomer {
		t.Fatalf("email = %v", email)
	}
}

func TestSignUpEmails(t *testing.T) {
	code := signUpNotice(SignUp{NewAccount: account(newcomer), Code: "012345"})
	have := signUpNotice(SignUp{NewAccount: account(pwOnly), Existing: true})
	for _, lang := range []string{"en", "fr"} {
		w := code.Words[lang]
		if !strings.Contains(strings.Join(w.Paragraphs, "\n"), "012345") || w.Button != "" || w.Subject == "" {
			t.Errorf("%s: the code's email = %+v", lang, w)
		}
		if w := have.Words[lang]; w.Button == "" || w.Subject == "" {
			t.Errorf("%s: the other email = %+v", lang, w)
		}
	}
	if have.Path != "/login" || have.To != pwOnly || have.Language != "fr" {
		t.Fatalf("notice = %+v", have)
	}
	// Without the key, the worker waits for one that has it.
	w, err := NewSignUpWorker(nil, messaging.Mailer{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Work(context.Background(), &river.Job[SignUpArgs]{}); err == nil {
		t.Fatal("worked without a key")
	}
}

// fakeInvitations are addresses by their invitation's token.
type fakeInvitations map[string]string

func (f fakeInvitations) Invited(_ context.Context, token, email string) (bool, error) {
	return f[token] != "" && strings.EqualFold(f[token], email), nil
}

// While sign-up is closed, someone invited creates an account with the
// address invited, and nobody else does.
func TestInvitedPeopleCreateAccountsWhileClosed(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	invitations := fakeInvitations{"inv-1": newcomer}
	h.s.invitations = invitations
	h.z.settings.RegisterAllowed = false
	for _, tt := range []struct{ token, email string }{{"", newcomer}, {"inv-2", newcomer}, {"inv-1", "other@example.org"}} {
		_, err := h.s.StartSignUp(ctx, addr, authReq, tt.token, account(tt.email))
		wantErr(t, err, ErrSignUpClosed)
	}
	if f.last != nil {
		t.Fatal("a code was emailed")
	}
	state, err := h.s.StartSignUp(ctx, addr, authReq, "inv-1", account(newcomer))
	if err != nil {
		t.Fatal(err)
	}
	if state, _, err = h.s.SignUpCode(ctx, addr, state, f.last.Code); err != nil {
		t.Fatal(err)
	}
	// Revoked meanwhile.
	delete(invitations, "inv-1")
	_, err = h.s.FinishSignUp(ctx, addr, state, pw)
	wantErr(t, err, ErrSignUpClosed)
	invitations["inv-1"] = newcomer
	step, err := h.s.FinishSignUp(ctx, addr, state, pw)
	wantNext(t, step, err, NextSetupRequired)
	if len(h.z.created) != 1 {
		t.Fatalf("created = %+v", h.z.created)
	}
}

func TestInvitedPeopleCreateAccountsWithAProviderWhileClosed(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	h.s.invitations = fakeInvitations{"inv-1": gmail, "inv-2": newcomer}
	h.z.settings.RegisterAllowed = false
	step, err := h.provider(Google, googleID)
	step = wantNext(t, step, err, NextProviderUnlinked)
	for _, tt := range []struct{ token, email string }{{"", gmail}, {"inv-2", gmail}} {
		_, err := h.s.StartProviderSignUp(ctx, addr, step.State, tt.token, account(tt.email))
		wantErr(t, err, ErrSignUpClosed)
	}
	// The address invited is proved with a code, as ever.
	sent, err := h.s.StartProviderSignUp(ctx, addr, step.State, "inv-2", account(newcomer))
	sent = wantNext(t, sent, err, NextEmailCode)
	made, err := h.s.ProviderSignUpCode(ctx, addr, sent.State, f.last.Code)
	wantNext(t, made, err, NextSetupRequired)
}
