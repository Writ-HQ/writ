package signin

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
)

// A signed-in person's own sign-in methods, in Settings (decision 0069,
// phase 2b). Their access token does not say when they signed in, so a
// change first confirms who they are in a new Zitadel session that no
// auth request is ever linked to: it signs nobody in.

// ErrLastMethod means the person could not sign in without the method.
var ErrLastMethod = errors.New("signin: the last sign-in method")

// Account is the signed-in person: their id in Writ and in Zitadel.
type Account struct {
	ID      uuid.UUID
	Subject string
}

// Recorder makes a change to someone's sign-in methods and records it as
// a security event. *auth.SignInMethods implements it.
type Recorder interface {
	Change(ctx context.Context, userID uuid.UUID, added bool, method string, change func() error) error
}

// Confirmation is what the person answered; at most one field is set.
type Confirmation struct {
	Password   string
	Code       string
	Credential map[string]any
}

func (c Confirmation) empty() bool {
	return c.Password == "" && c.Code == "" && len(c.Credential) == 0
}

// AccountMethods are the person's methods and what they may add.
type AccountMethods struct {
	Registered
	CanAdd []Method
}

// AccountMethods reads the person's sign-in methods.
func (s *Service) AccountMethods(ctx context.Context, who Account) (AccountMethods, error) {
	registered, err := s.z.Registered(ctx, who.Subject)
	if err != nil {
		return AccountMethods{}, s.zitadelError(err, ErrUnavailable)
	}
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return AccountMethods{}, s.zitadelError(err, ErrUnavailable)
	}
	return AccountMethods{Registered: registered, CanAdd: addable(registered, settings)}, nil
}

// addable: any number of passkeys and security keys, and one app.
func addable(r Registered, settings Settings) []Method {
	var out []Method
	for _, m := range offeredMethods(settings) {
		if m != MethodApp || !r.App {
			out = append(out, m)
		}
	}
	return out
}

// limitAccount counts one try for the account, whatever its address.
func (s *Service) limitAccount(ctx context.Context, who Account) error {
	if s.limiter == nil {
		return nil
	}
	d, err := s.limiter.Allow(ctx, "signin_account", who.ID.String(), LoginLimit)
	if err != nil {
		s.limiterKO(err)
		return nil
	}
	if !d.Allowed {
		return &LimitedError{RetryAfter: d.RetryAfter}
	}
	return nil
}

// openFor opens a state that is the person's own.
func (s *Service) openFor(who Account, sealed string, allowed ...step) (state, error) {
	st, err := s.open(sealed, allowed...)
	if err != nil {
		return state{}, err
	}
	if who.Subject == "" || st.UserID != who.Subject {
		return state{}, ErrExpired
	}
	return st, nil
}

// Confirmed reports whether sealed is a state, still good, in which the
// person confirmed who they are: for an action elsewhere in Writ that
// asks for it first, such as suspending a workspace (decision 0076). It
// implements platform.Confirmer.
func (s *Service) Confirmed(user auth.User, sealed string) bool {
	_, err := s.openFor(Account{ID: user.ID, Subject: user.Subject}, sealed, stepConfirmed)
	return err == nil
}

// Confirm starts confirming who the person is (no state), or takes the
// next answer. NextDone carries a state that allows changes for Lifetime.
func (s *Service) Confirm(ctx context.Context, who Account, sealed string, answer Confirmation) (Step, error) {
	if who.Subject == "" {
		return Step{}, ErrInvalid
	}
	if sealed == "" && !answer.empty() || sealed != "" && answer.empty() {
		return Step{}, ErrInvalid
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return Step{}, err
	}
	if sealed == "" {
		return s.startConfirm(ctx, who)
	}
	st, err := s.openFor(who, sealed, stepConfirm, stepConfirmCode, stepConfirmKey)
	if err != nil {
		return Step{}, err
	}
	var factor Factor
	wrong := ErrFailed
	switch {
	case st.Step == stepConfirm && answer.Password != "" && len(answer.Password) <= 1000:
		factor.Password = answer.Password
	case st.Step == stepConfirmCode && answer.Code != "":
		factor.TOTP, wrong = answer.Code, ErrCode
	case st.Step != stepConfirmCode && len(answer.Credential) > 0:
		factor.WebAuthn = answer.Credential
	default:
		return Step{}, ErrInvalid
	}
	session, err := s.z.Check(ctx, Session{ID: st.SessionID, Token: st.Token}, factor, nil)
	if err != nil {
		return Step{}, s.zitadelError(err, wrong)
	}
	st.Token = session.Token
	return s.nextConfirm(ctx, st, session)
}

func (s *Service) startConfirm(ctx context.Context, who Account) (Step, error) {
	session, err := s.z.CreateUserSession(ctx, who.Subject)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrUnavailable)
	}
	methods, err := s.z.Methods(ctx, who.Subject)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st := state{UserID: who.Subject, SessionID: session.ID, Step: stepConfirm, Expires: s.now().Add(Lifetime)}
	out := Step{Next: NextPassword}
	if has(methods, methodPasskey) {
		if session, err = s.z.Check(ctx, session, Factor{}, &Challenge{Domain: s.domain, Verify: true}); err != nil {
			return Step{}, s.zitadelError(err, ErrExpired)
		}
		out = Step{Next: NextPasskey, WebAuthn: session.WebAuthn, PasswordAllowed: has(methods, methodPassword)}
	}
	st.Token = session.Token
	if out.Next == NextPassword && !has(methods, methodPassword) && (has(methods, methodTOTP) || has(methods, methodU2F)) {
		// An account that signs in with a provider: its second step says
		// who it is.
		return s.confirmSecondStep(ctx, st, session, methods)
	}
	return s.answer(st, out)
}

// confirmSecondStep asks for the authenticator app, a security key or a
// passkey.
func (s *Service) confirmSecondStep(ctx context.Context, st state, session Session, methods []string) (Step, error) {
	if has(methods, methodTOTP) {
		st.Step = stepConfirmCode
		return s.answer(st, Step{Next: NextCode})
	}
	key := has(methods, methodU2F)
	next := NextSecurityKey
	if !key {
		next = NextPasskey
	}
	session, err := s.z.Check(ctx, session, Factor{}, &Challenge{Domain: s.domain, Verify: !key})
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.Token, st.Step = session.Token, stepConfirmKey
	return s.answer(st, Step{Next: next, WebAuthn: session.WebAuthn})
}

// nextConfirm: a passkey that verified the person, or a password with
// their second step when they have one, whether or not MFA is forced; or
// the second step alone for an account that has no password.
func (s *Service) nextConfirm(ctx context.Context, st state, session Session) (Step, error) {
	f, err := s.z.Factors(ctx, session)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	methods, err := s.z.Methods(ctx, st.UserID)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	app, key, passkey := has(methods, methodTOTP), has(methods, methodU2F), has(methods, methodPasskey)
	byPasskey := f.UserVerified && !f.WebAuthn.IsZero()
	secondStep := !f.TOTP.IsZero() || !f.WebAuthn.IsZero() || !app && !key && !passkey
	// With no password, the second step alone: see startConfirm.
	byStep := !has(methods, methodPassword) && has(methods, methodProvider) && (!f.TOTP.IsZero() || !f.WebAuthn.IsZero())
	if byPasskey || byStep || !f.Password.IsZero() && secondStep {
		// The session is left behind: what follows needs only to know
		// who it was, and when.
		return s.answer(state{UserID: st.UserID, Step: stepConfirmed, Expires: s.now().Add(Lifetime)}, Step{Next: NextDone})
	}
	if f.Password.IsZero() {
		return Step{}, ErrFailed
	}
	return s.confirmSecondStep(ctx, st, session, methods)
}

// AddMethod starts adding a method, once confirmed.
func (s *Service) AddMethod(ctx context.Context, who Account, sealed string, method Method) (Setup, error) {
	st, err := s.openFor(who, sealed, stepConfirmed, stepAdding)
	if err != nil {
		return Setup{}, err
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return Setup{}, err
	}
	have, err := s.AccountMethods(ctx, who)
	if err != nil {
		return Setup{}, err
	}
	if !contains(have.CanAdd, method) {
		return Setup{}, ErrInvalid
	}
	out := Setup{Method: method}
	st.SetupID = ""
	if method == MethodApp {
		out.TOTPURI, out.TOTPSecret, err = s.z.AddTOTP(ctx, who.Subject)
	} else {
		st.SetupID, out.WebAuthn, err = s.z.StartWebAuthn(ctx, who.Subject, s.domain, method == MethodPasskey)
	}
	if err != nil {
		return Setup{}, s.zitadelError(err, ErrExpired)
	}
	// The same expiry: adding does not make the confirmation last longer.
	st.Step, st.SetupMethod = stepAdding, string(method)
	out.State, err = s.sealer.seal(st)
	return out, err
}

func contains(methods []Method, m Method) bool {
	for _, x := range methods {
		if x == m {
			return true
		}
	}
	return false
}

// FinishMethod adds the method with the app's first code or the
// browser's new credential.
func (s *Service) FinishMethod(ctx context.Context, who Account, rec Recorder, sealed, code string, credential map[string]any) error {
	st, err := s.openFor(who, sealed, stepAdding)
	if err != nil {
		return err
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return err
	}
	method := Method(st.SetupMethod)
	if method == MethodApp && code == "" || method != MethodApp && len(credential) == 0 {
		return ErrInvalid
	}
	return rec.Change(ctx, who.ID, true, st.SetupMethod, func() error {
		if method == MethodApp {
			if err := s.z.VerifyTOTP(ctx, who.Subject, code); err != nil {
				return s.zitadelError(err, ErrCode)
			}
			return nil
		}
		passkey := method == MethodPasskey
		if err := s.z.FinishWebAuthn(ctx, who.Subject, st.SetupID, passkey, credential, s.keyName(passkey)); err != nil {
			return s.zitadelError(err, ErrFailed)
		}
		return nil
	})
}

// RemoveMethod removes a method, unless the person could not sign in
// without it.
func (s *Service) RemoveMethod(ctx context.Context, who Account, rec Recorder, sealed string, method Method, id string) error {
	if _, err := s.openFor(who, sealed, stepConfirmed, stepAdding); err != nil {
		return err
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return err
	}
	// Checked inside the change, which one person's changes take in turn.
	return rec.Change(ctx, who.ID, false, string(method), func() error {
		have, err := s.z.Registered(ctx, who.Subject)
		if err != nil {
			return s.zitadelError(err, ErrUnavailable)
		}
		left, ok := without(have, method, id)
		if !ok {
			return ErrInvalid
		}
		methods, err := s.z.Methods(ctx, who.Subject)
		if err != nil {
			return s.zitadelError(err, ErrUnavailable)
		}
		if !canSignIn(left, has(methods, methodPassword)) {
			return ErrLastMethod
		}
		if err := s.z.RemoveMethod(ctx, who.Subject, method, id); err != nil {
			return s.zitadelError(err, ErrUnavailable)
		}
		return nil
	})
}

// canSignIn: a passkey alone, or a password or a provider still offered
// with a second step.
func canSignIn(r Registered, password bool) bool {
	first := password
	for _, l := range r.Links {
		first = first || l.Kind != ""
	}
	return len(r.Passkeys) > 0 || first && (r.App || len(r.SecurityKeys) > 0)
}

// without is r less one method; ok is false if r does not have it.
func without(r Registered, method Method, id string) (left Registered, ok bool) {
	drop := func(keys []Key) []Key {
		var out []Key
		for _, k := range keys {
			if k.ID == id {
				ok = true
				continue
			}
			out = append(out, k)
		}
		return out
	}
	switch method {
	case MethodPasskey:
		r.Passkeys = drop(r.Passkeys)
	case MethodSecurityKey:
		r.SecurityKeys = drop(r.SecurityKeys)
	case MethodApp:
		ok, r.App = r.App, false
	case MethodProvider:
		var links []Link
		for _, l := range r.Links {
			if l.id() == id {
				ok = true
				continue
			}
			links = append(links, l)
		}
		r.Links = links
	}
	return r, ok
}
