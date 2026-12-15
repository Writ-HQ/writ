package signin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

const (
	pw       = "Fictional-pass-1!"
	addr     = "203.0.113.7"
	authReq  = "ar-1"
	pwOnly   = "pat@example.org"
	withApp  = "sam@example.org"
	withKey  = "lee@example.org"
	withPass = "kim@example.org"
	both     = "ali@example.org"
)

type harness struct {
	t     *testing.T
	z     *fakeZitadel
	s     *Service
	clock time.Time
	slept time.Duration
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, clock: time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)}
	now := func() time.Time { return h.clock }
	h.z = newFake(now)
	h.z.users[pwOnly] = &fakeUser{id: "u-1", password: pw, methods: []string{methodPassword}}
	h.z.users[withApp] = &fakeUser{id: "u-2", password: pw, totp: "123456", methods: []string{methodPassword, methodTOTP}}
	h.z.users[withKey] = &fakeUser{id: "u-3", password: pw, methods: []string{methodPassword, methodU2F}}
	h.z.users[withPass] = &fakeUser{id: "u-4", password: pw, verifies: true, methods: []string{methodPassword, methodPasskey}}
	h.z.users[both] = &fakeUser{id: "u-5", password: pw, verifies: true, totp: "654321", methods: []string{methodPassword, methodTOTP, methodPasskey}}
	s, err := NewService(Options{Zitadel: h.z, StateKey: make([]byte, 32), WebOrigin: "https://app.example.org", PasskeyDomain: "app.example.org"}) //nolint:gosec // a fictional key
	if err != nil {
		t.Fatal(err)
	}
	s.now = now
	s.sleep = func(_ context.Context, d time.Duration) { h.slept += d }
	h.s = s
	return h
}

func (h *harness) start(login string) Step {
	h.t.Helper()
	step, err := h.s.Start(context.Background(), addr, authReq, login)
	if err != nil {
		h.t.Fatalf("start: %v", err)
	}
	return step
}

func (h *harness) password(state, password string) (Step, error) {
	return h.s.Password(context.Background(), addr, state, password)
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func wantNext(t *testing.T, step Step, err error, want Next) Step {
	t.Helper()
	if err != nil {
		t.Fatalf("error = %v, want next %s", err, want)
	}
	if step.Next != want {
		t.Fatalf("next = %s, want %s", step.Next, want)
	}
	return step
}

func TestPasswordThenAuthenticatorApp(t *testing.T) {
	h := newHarness(t)
	step := h.start(withApp)
	wantNext(t, step, nil, NextPassword)
	step, err := h.password(step.State, pw)
	step = wantNext(t, step, err, NextCode)
	if h.z.finished != 0 {
		t.Fatal("finished before the second step")
	}
	_, err = h.s.Code(context.Background(), addr, step.State, "000000")
	wantErr(t, err, ErrCode)
	done, err := h.s.Code(context.Background(), addr, step.State, "123456")
	wantNext(t, done, err, NextDone)
	if !strings.HasPrefix(done.CallbackURL, "https://app.example.org/api/auth/callback?") || done.State != "" {
		t.Fatalf("done = %+v", done)
	}
}

func TestWrongPassword(t *testing.T) {
	h := newHarness(t)
	step := h.start(withApp)
	_, err := h.password(step.State, "wrong")
	wantErr(t, err, ErrFailed)
}

// shape is what a first step shows of itself: its next step and the
// form of its passkey challenge, without the values.
func shape(t *testing.T, s Step) string {
	t.Helper()
	pk, _ := s.WebAuthn["publicKey"].(map[string]any)
	allow, _ := pk["allowCredentials"].([]any)
	keys := slices.Sorted(maps.Keys(pk))
	var allowKeys []string
	if len(allow) > 0 {
		allowKeys = slices.Sorted(maps.Keys(allow[0].(map[string]any)))
	}
	return fmt.Sprintf("%s %v allow=%d %v timeout=%v pw=%v", s.Next, keys, len(allow), allowKeys, pk["timeout"], s.PasswordAllowed)
}

// Every address gets the same first step, whether it has an account, a
// passkey or neither (decision 0069): a password, or a passkey on a click.
// An address with no account or no passkey is then refused as a wrong
// password or passkey would be, after a delay.
func TestFirstStepIsTheSameForEveryAddress(t *testing.T) {
	h := newHarness(t)
	withKey := h.start(withPass)
	pwOnlyStep := h.start(pwOnly)
	unknown := h.start("nobody@example.org")
	if withKey.Next != NextPassword || shape(t, withKey) != shape(t, pwOnlyStep) || shape(t, withKey) != shape(t, unknown) || unknown.State == "" {
		t.Fatalf("passkey %s / password only %s / unknown %s", shape(t, withKey), shape(t, pwOnlyStep), shape(t, unknown))
	}
	if h.slept == 0 {
		t.Fatal("no delay for an unknown address")
	}
	// A decoy's credential id is the same for the same address, and
	// differs between addresses.
	id := func(s Step) string {
		return s.WebAuthn["publicKey"].(map[string]any)["allowCredentials"].([]any)[0].(map[string]any)["id"].(string)
	}
	again := h.start("Nobody@example.org")
	if id(unknown) != id(again) || id(unknown) == id(pwOnlyStep) || unknown.WebAuthn["publicKey"].(map[string]any)["challenge"] == again.WebAuthn["publicKey"].(map[string]any)["challenge"] {
		t.Fatal("decoy ids are not stable per address, or challenges repeat")
	}
	for _, s := range []Step{unknown, pwOnlyStep} {
		slept := h.slept
		_, err := h.s.Passkey(context.Background(), addr, s.State, map[string]any{"id": "cred-1"})
		wantErr(t, err, ErrFailed)
		if h.slept == slept {
			t.Fatal("no delay for a decoy passkey")
		}
	}
	_, err := h.password(unknown.State, pw)
	wantErr(t, err, ErrFailed)
	// The password-only account still signs in with its password.
	step, err := h.password(pwOnlyStep.State, pw)
	wantNext(t, step, err, NextSetupRequired)
}

func TestPasswordAloneOnlyWithoutForceMFA(t *testing.T) {
	h := newHarness(t)
	step, err := h.password(h.start(pwOnly).State, pw)
	wantNext(t, step, err, NextSetupRequired)
	if step.State == "" || len(step.SetupMethods) != 3 || step.SetupMethods[0] != MethodPasskey || h.z.finished != 0 {
		t.Fatalf("set-up step = %+v, finished %d", step, h.z.finished)
	}

	h = newHarness(t)
	h.z.settings.ForceMFA = false
	step, err = h.password(h.start(pwOnly).State, pw)
	wantNext(t, step, err, NextDone)

	// Force MFA for local users only covers everyone who has a password.
	h = newHarness(t)
	h.z.settings.ForceMFA, h.z.settings.ForceMFALocalOnly = false, true
	step, err = h.password(h.start(pwOnly).State, pw)
	wantNext(t, step, err, NextSetupRequired)
}

func TestPasskeySignsInAlone(t *testing.T) {
	h := newHarness(t)
	step := h.start(withPass)
	wantNext(t, step, nil, NextPassword)
	if step.WebAuthn == nil {
		t.Fatalf("first step = %+v", step)
	}
	if c := h.z.challenges[0]; !c.Verify || c.Domain != "app.example.org" {
		t.Fatalf("challenge = %+v", c)
	}
	_, err := h.s.Passkey(context.Background(), addr, step.State, map[string]any{"id": "other"})
	wantErr(t, err, ErrFailed)
	done, err := h.s.Passkey(context.Background(), addr, step.State, map[string]any{"id": "cred-1"})
	wantNext(t, done, err, NextDone)
}

func TestPasskeyThatDidNotVerifyTheUser(t *testing.T) {
	h := newHarness(t)
	h.z.users[withPass].verifies = false
	step := h.start(withPass)
	_, err := h.s.Passkey(context.Background(), addr, step.State, map[string]any{"id": "cred-1"})
	wantErr(t, err, ErrFailed)
	if h.z.finished != 0 {
		t.Fatal("finished without user verification")
	}
}

// Choosing the password when there is a passkey: the authenticator app
// comes first; without one, the passkey is asked for after the password.
func TestPasswordInsteadOfPasskey(t *testing.T) {
	h := newHarness(t)
	step, err := h.password(h.start(both).State, pw)
	wantNext(t, step, err, NextCode)

	h = newHarness(t)
	step, err = h.password(h.start(withPass).State, pw)
	step = wantNext(t, step, err, NextPasskey)
	if step.WebAuthn == nil || !h.z.challenges[len(h.z.challenges)-1].Verify {
		t.Fatalf("step = %+v, challenges %+v", step, h.z.challenges)
	}
	done, err := h.s.Passkey(context.Background(), addr, step.State, map[string]any{"id": "cred-1"})
	wantNext(t, done, err, NextDone)
}

func TestSecurityKeyAfterPassword(t *testing.T) {
	h := newHarness(t)
	step, err := h.password(h.start(withKey).State, pw)
	step = wantNext(t, step, err, NextSecurityKey)
	if c := h.z.challenges[len(h.z.challenges)-1]; c.Verify {
		t.Fatalf("a security key was asked to verify the user: %+v", c)
	}
	done, err := h.s.Passkey(context.Background(), addr, step.State, map[string]any{"id": "cred-1"})
	wantNext(t, done, err, NextDone)
}

func TestLocked(t *testing.T) {
	h := newHarness(t)
	step := h.start(withApp)
	h.z.users[withApp].locked = true
	_, err := h.password(step.State, pw)
	wantErr(t, err, ErrLockedOut)

	h = newHarness(t)
	h.z.users[withApp].lockedAtStart = true
	step = h.start(withApp)
	if step.Next != NextPassword {
		t.Fatalf("locked account's first step = %s", step.Next)
	}
	_, err = h.password(step.State, pw)
	wantErr(t, err, ErrLockedOut)
}

func TestStepsOutOfOrder(t *testing.T) {
	h := newHarness(t)
	first := h.start(withApp)
	_, err := h.s.Code(context.Background(), addr, first.State, "123456")
	wantErr(t, err, ErrInvalid)
	code, err := h.password(first.State, pw)
	wantNext(t, code, err, NextCode)
	_, err = h.password(code.State, pw)
	wantErr(t, err, ErrInvalid)
}

func TestStateExpiresAndIsSealed(t *testing.T) {
	h := newHarness(t)
	step := h.start(withApp)
	_, err := h.password(step.State+"x", pw)
	wantErr(t, err, ErrExpired)
	_, err = h.password("", pw)
	wantErr(t, err, ErrExpired)
	h.clock = h.clock.Add(Lifetime)
	_, err = h.password(step.State, pw)
	wantErr(t, err, ErrExpired)
}

func TestUnknownAuthRequest(t *testing.T) {
	h := newHarness(t)
	_, err := h.s.Start(context.Background(), addr, "ar-gone", withApp)
	wantErr(t, err, ErrExpired)
	h.z.down = true
	_, err = h.s.Start(context.Background(), addr, authReq, withApp)
	wantErr(t, err, ErrUnavailable)
}

func TestInvalidLoginName(t *testing.T) {
	h := newHarness(t)
	for _, v := range []string{"", " ", "a b@example.org", strings.Repeat("a", 201), "x\x00@example.org"} {
		_, err := h.s.Start(context.Background(), addr, authReq, v)
		wantErr(t, err, ErrInvalid)
	}
}

func TestCallbackMustBeTheWebApps(t *testing.T) {
	h := newHarness(t)
	h.z.settings.ForceMFA = false
	h.z.callback = "https://elsewhere.example.net/api/auth/callback?code=c-1"
	_, err := h.password(h.start(pwOnly).State, pw)
	if err == nil || errors.Is(err, ErrFailed) {
		t.Fatalf("error = %v, want a configuration error", err)
	}
}

// The state carries no email address.
func TestStateHoldsNoLoginName(t *testing.T) {
	h := newHarness(t)
	st, err := h.s.sealer.open(h.start(withApp).State, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(st.Login, "@") || st.Login != loginKey(" SAM@example.org ") {
		t.Fatalf("login = %q", st.Login)
	}
}

type countingLimiter struct {
	allowed map[string]int
	seen    map[string]int
	err     error
}

func (l *countingLimiter) Allow(_ context.Context, scope, key string, _ ratelimit.Limit) (ratelimit.Decision, error) {
	if l.err != nil {
		return ratelimit.Decision{}, l.err
	}
	l.seen[scope+"/"+key]++
	if l.seen[scope+"/"+key] > l.allowed[scope] {
		return ratelimit.Decision{RetryAfter: 30 * time.Second}, nil
	}
	return ratelimit.Decision{Allowed: true}, nil
}

func TestLimits(t *testing.T) {
	h := newHarness(t)
	l := &countingLimiter{allowed: map[string]int{"signin_address": 100, "signin_login": 2}, seen: map[string]int{}}
	h.s.limiter = l
	step := h.start(withApp)
	_, err := h.password(step.State, "wrong")
	wantErr(t, err, ErrFailed)
	_, err = h.password(step.State, pw)
	var limited *LimitedError
	if !errors.As(err, &limited) || limited.RetryAfter != 30*time.Second {
		t.Fatalf("error = %v, want limited", err)
	}
	if l.seen["signin_address/"+addr] != 3 {
		t.Fatalf("address counted %d times", l.seen["signin_address/"+addr])
	}

	// A failing limiter lets tries through and is reported.
	var reported error
	h = newHarness(t)
	h.s.limiter, h.s.limiterKO = &countingLimiter{err: errors.New("redis down")}, func(err error) { reported = err }
	h.start(withApp)
	if reported == nil {
		t.Fatal("limiter failure not reported")
	}
}

// setupStep signs in with a password-only account under Force MFA, up to
// setup_required.
func (h *harness) setupStep() Step {
	h.t.Helper()
	step, err := h.password(h.start(pwOnly).State, pw)
	return wantNext(h.t, step, err, NextSetupRequired)
}

func TestSetupAuthenticatorApp(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	setup, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodApp)
	if err != nil || setup.TOTPURI == "" || setup.TOTPSecret == "" || setup.WebAuthn != nil {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	_, err = h.s.FinishSetup(ctx, addr, setup.State, "000000", nil)
	wantErr(t, err, ErrCode)
	// The first code adds the app and completes the sign-in.
	done, err := h.s.FinishSetup(ctx, addr, setup.State, "246810", nil)
	wantNext(t, done, err, NextDone)
	if !has(h.z.users[pwOnly].methods, methodTOTP) {
		t.Fatal("the app was not added")
	}
}

func TestSetupPasskey(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	setup, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodPasskey)
	if err != nil || setup.WebAuthn == nil || setup.TOTPURI != "" {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	_, err = h.s.FinishSetup(ctx, addr, setup.State, "", map[string]any{"id": "other"})
	wantErr(t, err, ErrFailed)
	// Added, then asked for once, verifying the user.
	step, err := h.s.FinishSetup(ctx, addr, setup.State, "", map[string]any{"id": "cred-1"})
	step = wantNext(t, step, err, NextPasskey)
	if c := h.z.challenges[len(h.z.challenges)-1]; !c.Verify || step.WebAuthn == nil {
		t.Fatalf("challenge = %+v, step %+v", c, step)
	}
	if names := h.z.users[pwOnly].names; len(names) != 1 || names[0] != "Passkey, 2026-12-11" {
		t.Fatalf("names = %v", names)
	}
	done, err := h.s.Passkey(ctx, addr, step.State, map[string]any{"id": "cred-1"})
	wantNext(t, done, err, NextDone)
}

func TestSetupSecurityKey(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	setup, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodSecurityKey)
	if err != nil || setup.WebAuthn == nil {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	step, err := h.s.FinishSetup(ctx, addr, setup.State, "", map[string]any{"id": "cred-1"})
	step = wantNext(t, step, err, NextSecurityKey)
	if c := h.z.challenges[len(h.z.challenges)-1]; c.Verify {
		t.Fatalf("a security key was asked to verify the user: %+v", c)
	}
	done, err := h.s.Passkey(ctx, addr, step.State, map[string]any{"id": "cred-1"})
	wantNext(t, done, err, NextDone)
}

func TestSetupMayChangeMethodUntilFinished(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodPasskey)
	if err != nil {
		t.Fatal(err)
	}
	app, err := h.s.StartSetup(ctx, addr, first.State, MethodApp)
	if err != nil || app.TOTPURI == "" {
		t.Fatalf("switching to the app: %+v, %v", app, err)
	}
	done, err := h.s.FinishSetup(ctx, addr, app.State, "246810", nil)
	wantNext(t, done, err, NextDone)
}

func TestSetupRefused(t *testing.T) {
	ctx := context.Background()

	// Only from the set-up step: not straight after the email.
	h := newHarness(t)
	_, err := h.s.StartSetup(ctx, addr, h.start(pwOnly).State, MethodApp)
	wantErr(t, err, ErrInvalid)

	// Not a method the instance does not offer.
	h = newHarness(t)
	state := h.setupStep().State
	h.z.settings.U2FAllowed = false
	_, err = h.s.StartSetup(ctx, addr, state, MethodSecurityKey)
	wantErr(t, err, ErrInvalid)

	// Not for an account that has a second step by now.
	h = newHarness(t)
	state = h.setupStep().State
	h.z.users[pwOnly].methods = append(h.z.users[pwOnly].methods, methodTOTP)
	_, err = h.s.StartSetup(ctx, addr, state, MethodPasskey)
	wantErr(t, err, ErrInvalid)

	// Not once the password check has run out.
	h = newHarness(t)
	state = h.setupStep().State
	h.z.settings.PasswordCheck = time.Nanosecond
	h.clock = h.clock.Add(time.Minute)
	_, err = h.s.StartSetup(ctx, addr, state, MethodApp)
	wantErr(t, err, ErrExpired)

	// Finishing needs the step started, and its code or credential.
	h = newHarness(t)
	state = h.setupStep().State
	_, err = h.s.FinishSetup(ctx, addr, state, "246810", nil)
	wantErr(t, err, ErrInvalid)
	app, _ := h.s.StartSetup(ctx, addr, state, MethodApp)
	_, err = h.s.FinishSetup(ctx, addr, app.State, "", nil)
	wantErr(t, err, ErrInvalid)
	key, _ := h.s.StartSetup(ctx, addr, state, MethodPasskey)
	_, err = h.s.FinishSetup(ctx, addr, key.State, "", nil)
	wantErr(t, err, ErrInvalid)

	// Nothing offered: no way to set one up here.
	h = newHarness(t)
	h.z.settings.PasskeysAllowed, h.z.settings.TOTPAllowed, h.z.settings.U2FAllowed = false, false, false
	step, err := h.password(h.start(pwOnly).State, pw)
	if step = wantNext(t, step, err, NextSetupRequired); step.State != "" {
		t.Fatalf("a state with nothing to set up: %+v", step)
	}
}
