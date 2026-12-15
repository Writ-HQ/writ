package signin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

const gmail = "robin@gmail.example"

// atProvider starts with a provider and comes back with an intent: the
// state, the attempt and the intent.
func (h *harness) atProvider(kind ProviderKind, who Identity) (string, string, Intent) {
	h.t.Helper()
	state, to, err := h.s.StartProvider(context.Background(), addr, authReq, kind, "fr")
	if err != nil {
		h.t.Fatalf("start: %v", err)
	}
	if !strings.HasPrefix(to, "https://provider.example.org/") {
		h.t.Fatalf("sent to %q", to)
	}
	back, err := url.Parse(h.z.success)
	if err != nil || !strings.HasPrefix(h.z.success, "https://app.example.org/fr/login/provider?") || back.Query().Get("authRequest") != authReq {
		h.t.Fatalf("back to %q", h.z.success)
	}
	h.z.n++
	in := Intent{ID: "in-" + state[:8], Token: "tok-in-" + state[:8]}
	h.z.intents[in.ID] = &fakeIntent{who: who}
	return state, back.Query().Get("attempt"), in
}

func (h *harness) provider(kind ProviderKind, who Identity) (Step, error) {
	h.t.Helper()
	state, attempt, in := h.atProvider(kind, who)
	return h.s.FinishProvider(context.Background(), addr, state, attempt, in)
}

func (h *harness) connected(login string, l Link) {
	u := h.z.users[login]
	u.links, u.methods = append(u.links, l), append(u.methods, methodProvider)
}

var (
	googleID   = Identity{ProviderID: "idp-g", ExternalID: "g-1", Email: gmail, EmailVerified: true, GivenName: "Robin", FamilyName: "Example"}
	facebookID = Identity{ProviderID: "idp-f", ExternalID: "f-1", Email: gmail}
)

func TestProviderSignsIn(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.connected(withApp, Link{ProviderID: "idp-g", ExternalID: "g-1"})
	// The second step is still asked for.
	step, err := h.provider(Google, googleID)
	step = wantNext(t, step, err, NextCode)
	if h.z.finished != 0 {
		t.Fatal("finished on the provider alone")
	}
	step, err = h.s.Code(ctx, addr, step.State, "123456")
	wantNext(t, step, err, NextDone)

	// An account with none adds one.
	h.z.requests[authReq] = true
	h.connected(pwOnly, Link{ProviderID: "idp-f", ExternalID: "f-1"})
	step, err = h.provider(Facebook, facebookID)
	step = wantNext(t, step, err, NextSetupRequired)
	setup, err := h.s.StartSetup(ctx, addr, step.State, MethodApp)
	if err != nil {
		t.Fatal(err)
	}
	h.z.users[pwOnly].totp = "246810"
	step, err = h.s.FinishSetup(ctx, addr, setup.State, "246810", nil)
	wantNext(t, step, err, NextDone)
}

func TestProviderNeedsItsOwnAttempt(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.connected(withApp, Link{ProviderID: "idp-g", ExternalID: "g-1"})
	state, attempt, in := h.atProvider(Google, googleID)
	_, err := h.s.FinishProvider(ctx, addr, state, "another", in)
	wantErr(t, err, ErrExpired)
	_, err = h.s.FinishProvider(ctx, addr, state, attempt, Intent{ID: in.ID, Token: "wrong"})
	wantErr(t, err, ErrExpired)
	// An intent of a provider the visitor did not choose.
	other, attempt2, _ := h.atProvider(Facebook, facebookID)
	_, err = h.s.FinishProvider(ctx, addr, other, attempt2, in)
	wantErr(t, err, ErrExpired)
	step, err := h.s.FinishProvider(ctx, addr, state, attempt, in)
	wantNext(t, step, err, NextCode)
	// Once.
	_, err = h.s.FinishProvider(ctx, addr, state, attempt, in)
	wantErr(t, err, ErrExpired)
	// The state is no other step's.
	_, err = h.password(state, pw)
	wantErr(t, err, ErrInvalid)
}

func TestProviderNotOffered(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	_, _, err := h.s.StartProvider(ctx, addr, authReq, Microsoft, "en")
	wantErr(t, err, ErrInvalid)
	_, _, err = h.s.StartProvider(ctx, addr, "no-such", Google, "en")
	wantErr(t, err, ErrExpired)
	_, _, err = h.s.StartProvider(ctx, addr, authReq, Google, "../x")
	wantErr(t, err, ErrInvalid)
	got, err := h.s.ReadRequest(ctx, addr, authReq)
	if err != nil || len(got.Providers) != 2 {
		t.Fatalf("request = %+v, %v", got, err)
	}
	// Zitadel would go ahead with it off.
	h.z.settings.ProvidersAllowed = false
	_, _, err = h.s.StartProvider(ctx, addr, authReq, Google, "en")
	wantErr(t, err, ErrInvalid)
	if got, _ := h.s.ReadRequest(ctx, addr, authReq); len(got.Providers) != 0 {
		t.Fatalf("offered %+v", got.Providers)
	}
}

// An address with an account is never matched to it, nor said to have one.
func TestUnlinkedProviderSaysNothing(t *testing.T) {
	h := newHarness(t)
	for _, email := range []string{withApp, newcomer} {
		who := googleID
		who.Email = email
		step, err := h.provider(Google, who)
		step = wantNext(t, step, err, NextProviderUnlinked)
		if p := step.Profile; p == nil || p.Kind != Google || p.Email != email || p.GivenName != "Robin" || p.SignUpOpen {
			t.Fatalf("profile = %+v", p)
		}
	}
	if len(h.z.users[withApp].links) != 0 {
		t.Fatal("linked by address")
	}
}

func TestConnectAProvider(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	step, err := h.provider(Google, googleID)
	unlinked := wantNext(t, step, err, NextProviderUnlinked).State
	_, err = h.s.StartConnect(ctx, addr, unlinked, "ar-2", withApp)
	wantErr(t, err, ErrExpired)
	step, err = h.s.StartConnect(ctx, addr, unlinked, authReq, withApp)
	step = wantNext(t, step, err, NextPassword)
	_, err = h.password(step.State, "wrong")
	wantErr(t, err, ErrFailed)
	step, err = h.password(step.State, pw)
	step = wantNext(t, step, err, NextCode)
	if len(h.z.users[withApp].links) != 0 {
		t.Fatal("connected before the second step")
	}
	step, err = h.s.Code(ctx, addr, step.State, "123456")
	wantNext(t, step, err, NextDone)
	if l := h.z.users[withApp].links; len(l) != 1 || l[0].ExternalID != "g-1" || l[0].UserName != gmail {
		t.Fatalf("links = %+v", l)
	}
	// Now it signs them in.
	h.z.requests[authReq] = true
	step, err = h.provider(Google, googleID)
	wantNext(t, step, err, NextCode)
	// And a state from before connects it to nobody else.
	h.z.requests[authReq] = true
	step, err = h.s.StartConnect(ctx, addr, unlinked, authReq, withPass)
	step = wantNext(t, step, err, NextPassword)
	_, err = h.s.Passkey(ctx, addr, step.State, cred)
	wantErr(t, err, ErrExpired)
	if len(h.z.users[withPass].links) != 0 {
		t.Fatal("connected twice")
	}
}

func TestProviderSignUpWithAVerifiedAddress(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	step, err := h.provider(Google, googleID)
	step = wantNext(t, step, err, NextProviderUnlinked)
	if !step.Profile.SignUpOpen {
		t.Fatal("sign-up is open")
	}
	_, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", NewAccount{Email: gmail, Language: "en"})
	wantErr(t, err, ErrInvalid)
	h.z.settings.RegisterAllowed = false
	_, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(gmail))
	wantErr(t, err, ErrSignUpClosed)
	h.z.settings.RegisterAllowed = true
	made, err := h.s.StartProviderSignUp(ctx, addr, step.State, "", account(strings.ToUpper(gmail)))
	wantNext(t, made, err, NextSetupRequired)
	if f.last != nil {
		t.Fatal("a code was emailed")
	}
	u := h.z.users[strings.ToUpper(gmail)]
	if u == nil || u.password != "" || len(u.links) != 1 || u.links[0].ExternalID != "g-1" {
		t.Fatalf("user = %+v", u)
	}

	// Someone whose address has an account is told to log in.
	who := googleID
	who.ExternalID, who.Email = "g-2", pwOnly
	step, err = h.provider(Google, who)
	step = wantNext(t, step, err, NextProviderUnlinked)
	_, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(pwOnly))
	wantErr(t, err, ErrAccountExists)
}

// Any other address is proved with an emailed code: one Google did not
// verify, one the visitor typed, and every one of another provider's.
func TestProviderSignUpWithACode(t *testing.T) {
	ctx := context.Background()
	unverified := googleID
	unverified.EmailVerified = false
	claims := facebookID
	claims.EmailVerified = true
	for _, c := range []struct {
		kind  ProviderKind
		who   Identity
		email string
	}{{Google, unverified, gmail}, {Google, googleID, newcomer}, {Facebook, claims, gmail}} {
		h, f := signUpHarness(t)
		step, err := h.provider(c.kind, c.who)
		step = wantNext(t, step, err, NextProviderUnlinked)
		step, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(c.email))
		step = wantNext(t, step, err, NextEmailCode)
		if len(h.z.created) != 0 {
			t.Fatal("created too early")
		}
		// Another code.
		step, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(c.email))
		step = wantNext(t, step, err, NextEmailCode)
		_, err = h.s.ProviderSignUpCode(ctx, addr, step.State, "nope")
		wantErr(t, err, ErrCode)
		// The state needs no password, and takes none.
		_, _, err = h.s.SignUpCode(ctx, addr, step.State, f.last.Code)
		wantErr(t, err, ErrInvalid)
		made, err := h.s.ProviderSignUpCode(ctx, addr, step.State, f.last.Code)
		wantNext(t, made, err, NextSetupRequired)
		if l := h.z.users[c.email].links; len(l) != 1 || l[0].ExternalID != c.who.ExternalID || !f.last.done {
			t.Fatalf("links = %+v", l)
		}
	}

	// An address with an account gets the same answer, and no code works.
	h, f := signUpHarness(t)
	step, err := h.provider(Facebook, claims)
	step = wantNext(t, step, err, NextProviderUnlinked)
	step, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(pwOnly))
	step = wantNext(t, step, err, NextEmailCode)
	if !f.last.Existing {
		t.Fatal("not told by email")
	}
	_, err = h.s.ProviderSignUpCode(ctx, addr, step.State, "")
	wantErr(t, err, ErrCode)
	if len(h.z.users[pwOnly].links) != 0 {
		t.Fatal("linked")
	}
}

// An account that signs in with a provider has no password to confirm
// with, so its second step says who it is.
func TestProviderAccountInSettings(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	const login = "google.only@example.org"
	l := Link{ProviderID: "idp-g", ExternalID: "g/1", Kind: Google}
	h.z.users[login] = &fakeUser{id: "u-9", totp: "135790", methods: []string{methodProvider, methodTOTP}, links: []Link{l}}
	step, err := h.confirm(login, "", Confirmation{})
	step = wantNext(t, step, err, NextCode)
	_, err = h.confirm(login, step.State, Confirmation{Code: "000000"})
	wantErr(t, err, ErrCode)
	step, err = h.confirm(login, step.State, Confirmation{Code: "135790"})
	state := wantNext(t, step, err, NextDone).State

	rec := &recorder{}
	for _, m := range []Method{MethodProvider, MethodApp} {
		id := ""
		if m == MethodProvider {
			id = l.id()
		}
		wantErr(t, h.s.RemoveMethod(ctx, h.account(login), rec, state, m, id), ErrLastMethod)
	}
	// With a password too, the provider can go.
	h.z.users[login].methods = append(h.z.users[login].methods, methodPassword)
	if err := h.s.RemoveMethod(ctx, h.account(login), rec, state, MethodProvider, "idp-g/g/1"); err != nil {
		t.Fatal(err)
	}
	if got := h.z.users[login].removed; len(got) != 1 || got[0] != "provider:idp-g/g/1" {
		t.Fatalf("removed = %v", got)
	}
	wantErr(t, h.s.RemoveMethod(ctx, h.account(login), rec, state, MethodProvider, "idp-g/other"), ErrInvalid)

	// A provider no longer offered is no way in.
	if canSignIn(Registered{App: true, Links: []Link{{ProviderID: "gone"}}}, false) {
		t.Fatal("a provider not offered counts")
	}
}

func TestProviderHandlers(t *testing.T) {
	ctx := context.Background()
	hs, _ := signUpHarness(t)
	h := NewHandler(hs.s, clientKey)
	body := &oapi.StartSignInProviderJSONRequestBody{AuthRequestId: authReq, Provider: "google", Language: "en"}
	r, _ := h.StartSignInProvider(ctx, oapi.StartSignInProviderRequestObject{Body: body, Params: oapi.StartSignInProviderParams{WritSignInKey: "wrong"}})
	if got, ok := r.(oapi.StartSignInProvider404JSONResponse); !ok || got.Code != apierror.NotFound {
		t.Fatalf("wrong key = %#v", r)
	}
	r, _ = h.StartSignInProvider(ctx, oapi.StartSignInProviderRequestObject{Body: body, Params: oapi.StartSignInProviderParams{WritSignInKey: clientKey}})
	if got, ok := r.(oapi.StartSignInProvider200JSONResponse); !ok || got.Url == "" || got.State == "" {
		t.Fatalf("start = %#v", r)
	}
	who := googleID
	who.Email = pwOnly
	step, err := hs.provider(Google, who)
	step = wantNext(t, step, err, NextProviderUnlinked)
	api := toAPI(step)
	if p := api.Provider; p == nil || p.Provider != oapi.SignInProviderGoogle || *p.Email != pwOnly || !p.SignUpOpen {
		t.Fatalf("provider = %+v", p)
	}
	up, _ := h.StartProviderSignUp(ctx, oapi.StartProviderSignUpRequestObject{Params: oapi.StartProviderSignUpParams{WritSignInKey: clientKey},
		Body: &oapi.StartProviderSignUpJSONRequestBody{State: step.State, Email: pwOnly, GivenName: "R", FamilyName: "E", Language: "en", TermsVersion: testTerms}})
	if got, ok := up.(oapi.StartProviderSignUp409JSONResponse); !ok || got.Code != apierror.AccountExists {
		t.Fatalf("sign-up = %#v", up)
	}
	st, _ := h.StartSignIn(ctx, oapi.StartSignInRequestObject{Params: oapi.StartSignInParams{WritSignInKey: clientKey},
		Body: &oapi.StartSignInJSONRequestBody{AuthRequestId: authReq, LoginName: withApp, State: &step.State}})
	if got, ok := st.(oapi.StartSignIn200JSONResponse); !ok || got.Next != oapi.SignInNextPassword {
		t.Fatalf("connect = %#v", st)
	}
}
