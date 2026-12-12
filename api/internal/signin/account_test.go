package signin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// recorder keeps the changes that succeeded.
type recorder struct{ changes []string }

func (r *recorder) Change(_ context.Context, _ uuid.UUID, added bool, method string, change func() error) error {
	if err := change(); err != nil {
		return err
	}
	verb := "removed "
	if added {
		verb = "added "
	}
	r.changes = append(r.changes, verb+method)
	return nil
}

func (h *harness) account(login string) Account {
	return Account{ID: uuid.NewSHA1(uuid.Nil, []byte(login)), Subject: h.z.users[login].id}
}

func (h *harness) confirm(login, state string, c Confirmation) (Step, error) {
	return h.s.Confirm(context.Background(), h.account(login), state, c)
}

var cred = map[string]any{"id": "cred-1"}

// confirmed is a state that allows changes, for an account with an app.
func (h *harness) confirmed() string {
	h.t.Helper()
	step, err := h.confirm(withApp, "", Confirmation{})
	step = wantNext(h.t, step, err, NextPassword)
	step, err = h.confirm(withApp, step.State, Confirmation{Password: pw})
	step = wantNext(h.t, step, err, NextCode)
	step, err = h.confirm(withApp, step.State, Confirmation{Code: "123456"})
	return wantNext(h.t, step, err, NextDone).State
}

func TestConfirm(t *testing.T) {
	h := newHarness(t)
	h.z.settings.ForceMFA = false // a second step is asked for all the same
	if h.confirmed() == "" {
		t.Fatal("no state")
	}

	// A passkey alone.
	step, err := h.confirm(withPass, "", Confirmation{})
	step = wantNext(t, step, err, NextPasskey)
	if step.WebAuthn == nil || !step.PasswordAllowed {
		t.Fatalf("passkey = %+v", step)
	}
	done, err := h.confirm(withPass, step.State, Confirmation{Credential: cred})
	wantNext(t, done, err, NextDone)
	// Or the password, and then the passkey still.
	_, err = h.confirm(withPass, step.State, Confirmation{Password: pw})
	wantErr(t, err, ErrFailed) // that session's token has been used
	step, _ = h.confirm(withPass, "", Confirmation{})
	step, err = h.confirm(withPass, step.State, Confirmation{Password: pw})
	wantNext(t, step, err, NextPasskey)

	// A security key after the password.
	step, _ = h.confirm(withKey, "", Confirmation{})
	step, err = h.confirm(withKey, step.State, Confirmation{Password: pw})
	step = wantNext(t, step, err, NextSecurityKey)
	done, err = h.confirm(withKey, step.State, Confirmation{Credential: cred})
	wantNext(t, done, err, NextDone)

	// Only a password: that is all there is to ask for.
	step, _ = h.confirm(pwOnly, "", Confirmation{})
	done, err = h.confirm(pwOnly, step.State, Confirmation{Password: pw})
	wantNext(t, done, err, NextDone)
	if h.z.finished != 0 {
		t.Fatal("confirming signed someone in")
	}
}

func TestConfirmed(t *testing.T) {
	h := newHarness(t)
	state := h.confirmed()
	who := h.account(withApp)
	user := auth.User{ID: who.ID, Subject: who.Subject}
	if !h.s.Confirmed(user, state) {
		t.Fatal("a fresh confirmation is refused")
	}
	other := h.account(withPass)
	start, err := h.confirm(withApp, "", Confirmation{})
	halfDone := wantNext(t, start, err, NextPassword).State
	for name, c := range map[string]struct {
		user  auth.User
		state string
	}{
		"no state":         {user, ""},
		"not a state":      {user, "nope"},
		"someone else's":   {auth.User{ID: other.ID, Subject: other.Subject}, state},
		"no Zitadel id":    {auth.User{ID: who.ID}, state},
		"a step half done": {user, halfDone},
	} {
		if h.s.Confirmed(c.user, c.state) {
			t.Errorf("%s: confirmed", name)
		}
	}
	h.clock = h.clock.Add(Lifetime + time.Second)
	if h.s.Confirmed(user, state) {
		t.Error("confirmed after the state expired")
	}
}

func TestConfirmRefused(t *testing.T) {
	h := newHarness(t)
	step, _ := h.confirm(withApp, "", Confirmation{})
	_, err := h.confirm(withApp, step.State, Confirmation{Password: "wrong"})
	wantErr(t, err, ErrFailed)
	_, err = h.confirm(withApp, step.State, Confirmation{Code: "123456"})
	wantErr(t, err, ErrInvalid)
	_, err = h.confirm(withApp, step.State, Confirmation{})
	wantErr(t, err, ErrInvalid)
	_, err = h.confirm(withApp, "", Confirmation{Password: pw})
	wantErr(t, err, ErrInvalid)
	// Someone else's state.
	_, err = h.confirm(pwOnly, step.State, Confirmation{Password: pw})
	wantErr(t, err, ErrExpired)
	// No subject, no account.
	_, err = h.s.Confirm(context.Background(), Account{}, "", Confirmation{})
	wantErr(t, err, ErrInvalid)

	code, _ := h.confirm(withApp, step.State, Confirmation{Password: pw})
	_, err = h.confirm(withApp, code.State, Confirmation{Code: "000000"})
	wantErr(t, err, ErrCode)
}

func TestStatesDoNotCross(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	who := h.account(withApp)
	rec := &recorder{}
	confirm, _ := h.confirm(withApp, "", Confirmation{})
	confirmed := h.confirmed()

	// A sign-in takes no state made in Settings.
	for _, state := range []string{confirm.State, confirmed} {
		_, err := h.password(state, pw)
		wantErr(t, err, ErrInvalid)
		_, err = h.s.Code(ctx, addr, state, "123456")
		wantErr(t, err, ErrInvalid)
		_, err = h.s.StartSetup(ctx, addr, state, MethodPasskey)
		wantErr(t, err, ErrInvalid)
	}
	// Settings takes none from a sign-in, nor one not yet confirmed, nor
	// another person's.
	for _, state := range []string{h.start(withApp).State, confirm.State} {
		_, err := h.s.AddMethod(ctx, who, state, MethodPasskey)
		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrExpired) {
			t.Fatalf("add: %v", err)
		}
		if err := h.s.RemoveMethod(ctx, who, rec, state, MethodApp, ""); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrExpired) {
			t.Fatalf("remove: %v", err)
		}
	}
	_, err := h.s.AddMethod(ctx, h.account(pwOnly), confirmed, MethodPasskey)
	wantErr(t, err, ErrExpired)
	wantErr(t, h.s.RemoveMethod(ctx, h.account(pwOnly), rec, confirmed, MethodApp, ""), ErrExpired)
	if len(rec.changes) != 0 {
		t.Fatalf("changes = %v", rec.changes)
	}
}

func TestAddMethods(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	who, rec := h.account(withApp), &recorder{}
	state := h.confirmed()

	_, err := h.s.AddMethod(ctx, who, state, MethodApp)
	wantErr(t, err, ErrInvalid) // they have one
	h.clock = h.clock.Add(6 * time.Minute)
	setup, err := h.s.AddMethod(ctx, who, state, MethodPasskey)
	if err != nil || setup.WebAuthn == nil {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	wantErr(t, h.s.FinishMethod(ctx, who, rec, setup.State, "", nil), ErrInvalid)
	wantErr(t, h.s.FinishMethod(ctx, who, rec, state, "", cred), ErrInvalid)
	wantErr(t, h.s.FinishMethod(ctx, who, rec, setup.State, "", map[string]any{"id": "x"}), ErrFailed)
	if err := h.s.FinishMethod(ctx, who, rec, setup.State, "", cred); err != nil {
		t.Fatal(err)
	}
	if len(rec.changes) != 1 || rec.changes[0] != "added passkey" {
		t.Fatalf("changes = %v", rec.changes)
	}
	// Adding does not extend the ten minutes.
	h.clock = h.clock.Add(5 * time.Minute)
	_, err = h.s.AddMethod(ctx, who, setup.State, MethodSecurityKey)
	wantErr(t, err, ErrExpired)

	// An app, with its first code.
	step, _ := h.confirm(pwOnly, "", Confirmation{})
	step, _ = h.confirm(pwOnly, step.State, Confirmation{Password: pw})
	who = h.account(pwOnly)
	if setup, err = h.s.AddMethod(ctx, who, step.State, MethodApp); err != nil || setup.TOTPSecret == "" {
		t.Fatalf("app = %+v, %v", setup, err)
	}
	wantErr(t, h.s.FinishMethod(ctx, who, rec, setup.State, "000000", nil), ErrCode)
	if err := h.s.FinishMethod(ctx, who, rec, setup.State, "246810", nil); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveMethods(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	who, rec := h.account(withApp), &recorder{}
	u := h.z.users[withApp]
	state := h.confirmed()

	wantErr(t, h.s.RemoveMethod(ctx, who, rec, state, MethodApp, ""), ErrLastMethod)
	u.securityKeys = []Key{{ID: "k-1", Name: "Key"}}
	wantErr(t, h.s.RemoveMethod(ctx, who, rec, state, MethodSecurityKey, "someone-elses"), ErrInvalid)
	wantErr(t, h.s.RemoveMethod(ctx, who, rec, state, "sms", ""), ErrInvalid)
	if err := h.s.RemoveMethod(ctx, who, rec, state, MethodSecurityKey, "k-1"); err != nil {
		t.Fatal(err)
	}
	// With no password, an app is no way in: the last passkey stays.
	u.methods, u.passkeys, u.securityKeys = []string{methodTOTP, methodPasskey}, []Key{{ID: "p-1"}}, nil
	wantErr(t, h.s.RemoveMethod(ctx, who, rec, state, MethodPasskey, "p-1"), ErrLastMethod)
	if len(u.removed) != 1 || len(rec.changes) != 1 || rec.changes[0] != "removed security_key" {
		t.Fatalf("removed %v, changes %v", u.removed, rec.changes)
	}
}

// refusingLimiter allows nothing and keeps what it was asked.
type refusingLimiter struct{ keys []string }

func (l *refusingLimiter) Allow(_ context.Context, scope, key string, _ ratelimit.Limit) (ratelimit.Decision, error) {
	l.keys = append(l.keys, scope+" "+key)
	return ratelimit.Decision{RetryAfter: time.Minute}, nil
}

func TestAccountLimit(t *testing.T) {
	h := newHarness(t)
	var asked refusingLimiter
	h.s.limiter = &asked
	_, err := h.confirm(withApp, "", Confirmation{})
	var limited *LimitedError
	if !errors.As(err, &limited) || len(asked.keys) != 1 || asked.keys[0] != "signin_account "+h.account(withApp).ID.String() {
		t.Fatalf("err %v, keys %v", err, asked.keys)
	}
}

func TestAccountHandler(t *testing.T) {
	hs := newHarness(t)
	rec := &recorder{}
	h := NewHandler(hs.s, clientKey).WithRecorder(rec)
	who := hs.account(withApp)
	ctx := auth.ContextWithUser(context.Background(), auth.User{ID: who.ID, Subject: who.Subject})

	got, err := h.GetSignInMethods(ctx, oapi.GetSignInMethodsRequestObject{})
	m, ok := got.(oapi.GetSignInMethods200JSONResponse)
	if !ok || !m.AuthenticatorApp || len(m.CanAdd) != 2 || m.Passkeys == nil {
		t.Fatalf("methods = %#v, %v", got, err)
	}
	first, _ := h.ConfirmSignInMethods(ctx, oapi.ConfirmSignInMethodsRequestObject{Body: &oapi.ConfirmSignInMethodsJSONRequestBody{}})
	if r, ok := first.(oapi.ConfirmSignInMethods200JSONResponse); !ok || r.Next != oapi.SignInNextPassword || r.State == nil {
		t.Fatalf("confirm = %#v", first)
	}
	bad := "nope"
	expired, _ := h.ConfirmSignInMethods(ctx, oapi.ConfirmSignInMethodsRequestObject{Body: &oapi.ConfirmSignInMethodsJSONRequestBody{State: &bad, Password: &bad}})
	if r, ok := expired.(oapi.ConfirmSignInMethods400JSONResponse); !ok || r.Code != apierror.SignInExpired {
		t.Fatalf("expired = %#v", expired)
	}
	state := hs.confirmed()
	last, _ := h.RemoveSignInMethod(ctx, oapi.RemoveSignInMethodRequestObject{Body: &oapi.RemoveSignInMethodJSONRequestBody{State: state, Method: oapi.SignInRemoveMethodAuthenticatorApp}})
	if r, ok := last.(oapi.RemoveSignInMethod409JSONResponse); !ok || r.Code != apierror.LastSignInMethod {
		t.Fatalf("last = %#v", last)
	}
	started, _ := h.StartSignInMethod(ctx, oapi.StartSignInMethodRequestObject{Body: &oapi.StartSignInMethodJSONRequestBody{State: state, Method: oapi.SignInSetupMethodPasskey}})
	s, ok := started.(oapi.StartSignInMethod200JSONResponse)
	if !ok || s.WebauthnCreationOptions == nil {
		t.Fatalf("start = %#v", started)
	}
	done, _ := h.FinishSignInMethod(ctx, oapi.FinishSignInMethodRequestObject{Body: &oapi.FinishSignInMethodJSONRequestBody{State: s.State, Credential: &cred}})
	if _, ok := done.(oapi.FinishSignInMethod204Response); !ok || len(rec.changes) != 1 {
		t.Fatalf("finish = %#v, %v", done, rec.changes)
	}

	// Not set up, and nobody signed in.
	off, _ := (*Handler)(nil).GetSignInMethods(ctx, oapi.GetSignInMethodsRequestObject{})
	if r, ok := off.(oapi.GetSignInMethods503JSONResponse); !ok || r.Code != apierror.ProviderNotConfigured {
		t.Fatalf("off = %#v", off)
	}
	if _, err := h.GetSignInMethods(context.Background(), oapi.GetSignInMethodsRequestObject{}); err == nil {
		t.Fatal("answered nobody")
	}
}
