// Package signin runs Writ's own sign-in pages against Zitadel (decision
// 0069). Zitadel stays the system of record for accounts, passwords,
// passkeys and lockout; the web app's server calls these operations, and
// they call Zitadel's Session API as the login client. Zitadel's
// CreateCallback does not apply Force MFA, so this package decides when a
// session may finish (complete, in policy.go).
//
// Nothing here logs an email address, a password or a code.
package signin

import (
	"context"
	"crypto/hmac"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// Outcomes the handler turns into responses.
var (
	// ErrFailed: wrong password, passkey or security key, or no such
	// account; never told apart.
	ErrFailed = errors.New("signin: failed")
	// ErrCode: wrong authenticator app code.
	ErrCode = errors.New("signin: wrong code")
	// ErrLockedOut: Zitadel has locked the account.
	ErrLockedOut = errors.New("signin: locked")
	// ErrExpired: start again (state too old or not Writ's, or Zitadel no
	// longer knows the auth request or the session).
	ErrExpired = errors.New("signin: expired")
	// ErrInvalid: the request is not acceptable (an empty or overlong
	// login name, or a step out of order).
	ErrInvalid = errors.New("signin: invalid request")
)

// LimitedError says a limit was reached, and when to try again.
type LimitedError struct{ RetryAfter time.Duration }

func (e *LimitedError) Error() string { return "signin: rate limited" }

// Limits on sign-in tries, on top of Zitadel's lockout (5 wrong
// passwords or codes; zitadel.tf).
var (
	// AddressLimit applies to each visitor address the web app forwards.
	AddressLimit = ratelimit.PerMinute(30)
	// LoginLimit applies to each login name, whoever tries it.
	LoginLimit = ratelimit.Limit{Rate: 20, Burst: 20, Period: 15 * time.Minute}
)

// Next is what the sign-in page asks for next.
type Next string

// The steps, as the API's SignInNext names them.
const (
	NextPasskey       Next = "passkey"
	NextPassword      Next = "password"
	NextCode          Next = "code"
	NextSecurityKey   Next = "security_key"
	NextSetupRequired Next = "setup_required"
	NextDone          Next = "done"
	// NextProviderUnlinked and NextEmailCode: provider.go.
	NextProviderUnlinked Next = "provider_unlinked"
	NextEmailCode        Next = "email_code"
)

// Step is the answer to each operation.
type Step struct {
	Next            Next
	State           string
	PasswordAllowed bool
	WebAuthn        map[string]any
	CallbackURL     string
	// SetupMethods, with NextSetupRequired: what the account may add.
	SetupMethods []Method
	// Profile, with NextProviderUnlinked: whose identity it is.
	Profile *Profile
}

// Method is a second step an account can add while signing in.
type Method string

// The methods, as the API's SignInSetupMethod names them.
const (
	MethodPasskey     Method = "passkey"
	MethodApp         Method = "authenticator_app"
	MethodSecurityKey Method = "security_key"
	// MethodProvider is a provider's account, which Settings can remove.
	MethodProvider Method = "provider"
)

// Setup is what the page shows to add a method.
type Setup struct {
	State  string
	Method Method
	// TOTPURI and TOTPSecret, for an authenticator app. Secret: never
	// logged.
	TOTPURI    string
	TOTPSecret string
	// WebAuthn, for a passkey or a security key: the options for
	// navigator.credentials.create.
	WebAuthn map[string]any
}

// Options configure a Service.
type Options struct {
	Zitadel Zitadel
	// StateKey seals states (SIGNIN_STATE_KEY).
	StateKey []byte
	// WebOrigin is the web app's origin; a sign-in finishes only at its
	// callback.
	WebOrigin string
	// PasskeyDomain is the WebAuthn relying party.
	PasskeyDomain string
	// Resets emails and records password resets; nil refuses them.
	Resets Resets
	// Notices records a way to sign in added while signing in, and
	// emails its person; nil records and emails nothing.
	Notices Notices
	// SignUps keeps accounts being created; nil refuses them.
	SignUps SignUps
	// Invitations lets invited people create an account while sign-up is
	// closed; nil lets none.
	Invitations Invitations
	// Profiles keeps Writ's copy of names and addresses; nil refuses
	// changes to them.
	Profiles Profiles
	// Terms keeps who agreed to which legal pages on creating an account;
	// nil keeps nothing.
	Terms Terms
	// Limiter counts tries; nil counts nothing.
	Limiter ratelimit.Limiter
	// OnLimiterError is told when the limiter fails (tries are then
	// allowed); nil ignores it.
	OnLimiterError func(error)
}

// Service runs sign-ins.
type Service struct {
	z           Zitadel
	sealer      *sealer
	resets      Resets
	notices     Notices
	signUps     SignUps
	invitations Invitations
	profiles    Profiles
	terms       Terms
	decoyKey    []byte
	origin      string
	callback    string
	domain      string
	limiter     ratelimit.Limiter
	limiterKO   func(error)
	now         func() time.Time
	sleep       func(context.Context, time.Duration)
}

// NewService returns a Service.
func NewService(o Options) (*Service, error) {
	s, err := newSealer(o.StateKey)
	if err != nil {
		return nil, err
	}
	ko := o.OnLimiterError
	if ko == nil {
		ko = func(error) {}
	}
	origin := strings.TrimRight(o.WebOrigin, "/")
	return &Service{
		z: o.Zitadel, sealer: s, resets: o.Resets, notices: o.Notices, signUps: o.SignUps, invitations: o.Invitations, profiles: o.Profiles, terms: o.Terms, origin: origin, callback: origin + "/api/auth/callback?",
		decoyKey: decoyKey(o.StateKey), domain: o.PasskeyDomain, limiter: o.Limiter, limiterKO: ko, now: time.Now, sleep: sleepCtx,
	}, nil
}

// decoyKey derives the key of decoy credential ids from the state key.
func decoyKey(stateKey []byte) []byte {
	mac := hmac.New(sha256.New, stateKey)
	mac.Write([]byte("writ sign-in decoy passkey"))
	return mac.Sum(nil)
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// limit counts one try from address for loginKey.
func (s *Service) limit(ctx context.Context, address, login string) error {
	for _, c := range []struct {
		scope, key string
		l          ratelimit.Limit
	}{{"signin_address", address, AddressLimit}, {"signin_login", login, LoginLimit}} {
		if err := s.limitOne(ctx, c.scope, c.key, c.l); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) limitOne(ctx context.Context, scope, key string, l ratelimit.Limit) error {
	if s.limiter == nil {
		return nil
	}
	d, err := s.limiter.Allow(ctx, scope, key, l)
	if err != nil {
		s.limiterKO(err)
		return nil
	}
	if !d.Allowed {
		return &LimitedError{RetryAfter: d.RetryAfter}
	}
	return nil
}

// validLoginName: Zitadel's login names are short and printable.
func validLoginName(v string) bool {
	if v == "" || len(v) > 200 || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// Start begins a sign-in for loginName on Zitadel's auth request.
func (s *Service) Start(ctx context.Context, address, authRequestID, loginName string) (Step, error) {
	return s.start(ctx, address, loginName, state{AuthRequest: authRequestID})
}

// start begins a sign-in with what st already holds.
func (s *Service) start(ctx context.Context, address, loginName string, st state) (Step, error) {
	loginName = strings.TrimSpace(loginName)
	if !validLoginName(loginName) || st.AuthRequest == "" || len(st.AuthRequest) > 200 {
		return Step{}, ErrInvalid
	}
	st.Login, st.Step, st.Expires = loginKey(loginName), stepFirst, s.now().Add(Lifetime)
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	if _, err := s.z.AuthRequest(ctx, st.AuthRequest); err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	began := time.Now()
	// Every address gets the same first step: a password, or a passkey
	// on a click. An account without a passkey (or no account) gets a
	// decoy challenge shaped like Zitadel's, so the answer does not say
	// which addresses have an account or a passkey.
	decoy := Step{Next: NextPassword, WebAuthn: s.decoy(loginName)}
	session, err := s.z.CreateSession(ctx, loginName, nil)
	if errors.Is(err, ErrUnknownUser) {
		// About as long as the calls an account would have needed.
		s.sleep(ctx, s.jitter(time.Since(began)))
		st.Unknown = true
		return s.answer(st, decoy)
	}
	if errors.Is(err, ErrLocked) {
		// Said at the password or passkey, as Zitadel's own pages do.
		st.Locked = true
		return s.answer(st, decoy)
	}
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.SessionID, st.Token = session.ID, session.Token
	factors, err := s.z.Factors(ctx, session)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.UserID = factors.UserID
	methods, err := s.z.Methods(ctx, st.UserID)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	if !has(methods, methodPasskey) {
		// As long as asking Zitadel for the challenge would have taken.
		s.sleep(ctx, s.jitter(time.Since(began)/4))
		st.Decoy = true
		return s.answer(st, decoy)
	}
	session, err = s.z.Check(ctx, session, Factor{}, &Challenge{Domain: s.domain, Verify: true})
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.Token = session.Token
	return s.answer(st, Step{Next: NextPassword, WebAuthn: session.WebAuthn})
}

// decoyTimeout and decoyCredential match what Zitadel gives (local
// Zitadel v4.21.0, 2026-12-16): five minutes, and a 32-byte id.
const decoyTimeout = 300000

// decoy is a passkey challenge for an address with no passkey: a fresh
// challenge, and one credential id that is the same each time for the
// address, so asking twice does not tell it from a real one.
func (s *Service) decoy(loginName string) map[string]any {
	challenge := make([]byte, 32)
	_, _ = cryptorand.Read(challenge)
	mac := hmac.New(sha256.New, s.decoyKey)
	mac.Write([]byte(strings.ToLower(loginName)))
	return map[string]any{"publicKey": map[string]any{
		"challenge":        base64.RawURLEncoding.EncodeToString(challenge),
		"rpId":             s.domain,
		"timeout":          decoyTimeout,
		"userVerification": "required",
		"allowCredentials": []any{map[string]any{"id": base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), "type": "public-key"}},
	}}
}

// jitter is a delay like d times two or three: what an account's
// further calls to Zitadel take.
func (s *Service) jitter(d time.Duration) time.Duration {
	d = min(max(d, 5*time.Millisecond), 2*time.Second)
	return 2*d + time.Duration(rand.Int64N(int64(d)+1)) //nolint:gosec // a delay, not a secret
}

// Password checks the password.
func (s *Service) Password(ctx context.Context, address, sealed, password string) (Step, error) {
	st, err := s.open(sealed, stepFirst)
	if err != nil {
		return Step{}, err
	}
	if password == "" || len(password) > 1000 {
		return Step{}, ErrInvalid
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	if st.Unknown {
		s.sleep(ctx, s.jitter(150*time.Millisecond))
		return Step{}, ErrFailed
	}
	if st.Locked {
		return Step{}, ErrLockedOut
	}
	session, err := s.z.Check(ctx, Session{ID: st.SessionID, Token: st.Token}, Factor{Password: password}, nil)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrFailed)
	}
	st.Token = session.Token
	return s.next(ctx, st, session)
}

// Code checks an authenticator app code.
func (s *Service) Code(ctx context.Context, address, sealed, code string) (Step, error) {
	st, err := s.open(sealed, stepCode)
	if err != nil {
		return Step{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	session, err := s.z.Check(ctx, Session{ID: st.SessionID, Token: st.Token}, Factor{TOTP: code}, nil)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrCode)
	}
	st.Token = session.Token
	return s.next(ctx, st, session)
}

// Passkey checks a passkey (first step) or a security key or passkey
// (after the password).
func (s *Service) Passkey(ctx context.Context, address, sealed string, credential map[string]any) (Step, error) {
	st, err := s.open(sealed, stepFirst, stepKey)
	if err != nil {
		return Step{}, err
	}
	if len(credential) == 0 {
		return Step{}, ErrInvalid
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	// At the first step, the answers a password would get, as long after.
	if st.Step == stepFirst && (st.Unknown || st.Decoy) {
		s.sleep(ctx, s.jitter(150*time.Millisecond))
		return Step{}, ErrFailed
	}
	if st.Locked {
		return Step{}, ErrLockedOut
	}
	session, err := s.z.Check(ctx, Session{ID: st.SessionID, Token: st.Token}, Factor{WebAuthn: credential}, nil)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrFailed)
	}
	st.Token = session.Token
	return s.next(ctx, st, session)
}

// next finishes the sign-in when the session is complete, or asks for
// what it lacks.
func (s *Service) next(ctx context.Context, st state, session Session) (Step, error) {
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	factors, err := s.z.Factors(ctx, session)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	if complete(factors, settings, s.now()) {
		if st.Connect {
			if err := s.connect(ctx, st); err != nil {
				return Step{}, err
			}
		}
		url, err := s.z.Finish(ctx, st.AuthRequest, session)
		if err != nil {
			return Step{}, s.zitadelError(err, ErrExpired)
		}
		if !strings.HasPrefix(url, s.callback) {
			// Zitadel's application must send sign-ins back to this web
			// app; anything else is a misconfiguration, and the URL
			// carries a code, so it is not logged.
			return Step{}, errors.New("signin: Zitadel's callback is not the web app's (check the application's redirect URIs and WEB_URL)")
		}
		return Step{Next: NextDone, CallbackURL: url}, nil
	}
	if !firstStep(factors, settings, s.now()) {
		// Only a check that failed to count, such as a passkey that did
		// not verify the user, gets here.
		return Step{}, ErrFailed
	}
	methods, err := s.z.Methods(ctx, st.UserID)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	switch {
	case has(methods, methodTOTP):
		st.Step = stepCode
		return s.answer(st, Step{Next: NextCode})
	case has(methods, methodU2F), has(methods, methodPasskey):
		// A security key, or a passkey, after the password; a passkey
		// would sign in alone, so it is asked to verify the user.
		verify := !has(methods, methodU2F)
		session, err = s.z.Check(ctx, session, Factor{}, &Challenge{Domain: s.domain, Verify: verify})
		if err != nil {
			return Step{}, s.zitadelError(err, ErrExpired)
		}
		st.Token, st.Step = session.Token, stepKey
		next := NextSecurityKey
		if verify {
			next = NextPasskey
		}
		return s.answer(st, Step{Next: next, WebAuthn: session.WebAuthn})
	}
	offered := offeredMethods(settings)
	if len(offered) == 0 {
		return Step{Next: NextSetupRequired}, nil
	}
	st.Step = stepSetup
	return s.answer(st, Step{Next: NextSetupRequired, SetupMethods: offered})
}

// offeredMethods are the steps the instance lets an account add, the
// preferred first: a passkey signs in alone.
func offeredMethods(s Settings) []Method {
	var out []Method
	if s.PasskeysAllowed {
		out = append(out, MethodPasskey)
	}
	if s.TOTPAllowed {
		out = append(out, MethodApp)
	}
	if s.U2FAllowed {
		out = append(out, MethodSecurityKey)
	}
	return out
}

// StartSetup starts adding method to an account that has a password, or
// a provider, and no second step (decision 0069, phase 2). The state may start another
// method instead until one is finished.
func (s *Service) StartSetup(ctx context.Context, address, sealed string, method Method) (Setup, error) {
	st, err := s.open(sealed, stepSetup, stepSetupStarted)
	if err != nil {
		return Setup{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Setup{}, err
	}
	if err := s.mayAddStep(ctx, st, method); err != nil {
		return Setup{}, err
	}
	out := Setup{Method: method}
	switch method {
	case MethodApp:
		// Adding again replaces an app added and never verified (checked
		// on v4.21.0).
		if out.TOTPURI, out.TOTPSecret, err = s.z.AddTOTP(ctx, st.UserID); err != nil {
			return Setup{}, s.zitadelError(err, ErrExpired)
		}
		st.SetupID = ""
	default:
		if st.SetupID, out.WebAuthn, err = s.z.StartWebAuthn(ctx, st.UserID, s.domain, method == MethodPasskey); err != nil {
			return Setup{}, s.zitadelError(err, ErrExpired)
		}
	}
	st.Step, st.SetupMethod = stepSetupStarted, string(method)
	if out.State, err = s.sealer.seal(st); err != nil {
		return Setup{}, err
	}
	return out, nil
}

// mayAddStep: the session's password or provider is still valid, the
// account has no second step, and the instance offers method. Only then
// may the first step alone add one.
func (s *Service) mayAddStep(ctx context.Context, st state, method Method) error {
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return s.zitadelError(err, ErrExpired)
	}
	factors, err := s.z.Factors(ctx, Session{ID: st.SessionID, Token: st.Token})
	if err != nil {
		return s.zitadelError(err, ErrExpired)
	}
	if !firstStep(factors, settings, s.now()) {
		return ErrExpired
	}
	methods, err := s.z.Methods(ctx, st.UserID)
	if err != nil {
		return s.zitadelError(err, ErrExpired)
	}
	if has(methods, methodTOTP) || has(methods, methodU2F) || has(methods, methodPasskey) {
		return ErrInvalid
	}
	for _, m := range offeredMethods(settings) {
		if m == method {
			return nil
		}
	}
	return ErrInvalid
}

// FinishSetup adds the method with the app's first code or the browser's
// new credential. The app's code also completes the sign-in; a new
// passkey or security key is then asked for once.
func (s *Service) FinishSetup(ctx context.Context, address, sealed, code string, credential map[string]any) (Step, error) {
	st, err := s.open(sealed, stepSetupStarted)
	if err != nil {
		return Step{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	session := Session{ID: st.SessionID, Token: st.Token}
	method := Method(st.SetupMethod)
	if method == MethodApp {
		if code == "" {
			return Step{}, ErrInvalid
		}
		if err := s.added(ctx, st, string(method), func() error { return s.z.VerifyTOTP(ctx, st.UserID, code) }); err != nil {
			return Step{}, s.zitadelError(err, ErrCode)
		}
		if session, err = s.z.Check(ctx, session, Factor{TOTP: code}, nil); err != nil {
			return Step{}, s.zitadelError(err, ErrCode)
		}
		st.Token = session.Token
		return s.next(ctx, st, session)
	}
	if len(credential) == 0 {
		return Step{}, ErrInvalid
	}
	passkey := method == MethodPasskey
	if err := s.added(ctx, st, string(method), func() error {
		return s.z.FinishWebAuthn(ctx, st.UserID, st.SetupID, passkey, credential, s.keyName(passkey))
	}); err != nil {
		return Step{}, s.zitadelError(err, ErrFailed)
	}
	if session, err = s.z.Check(ctx, session, Factor{}, &Challenge{Domain: s.domain, Verify: passkey}); err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.Token, st.Step, st.SetupMethod, st.SetupID = session.Token, stepKey, "", ""
	next := NextSecurityKey
	if passkey {
		next = NextPasskey
	}
	return s.answer(st, Step{Next: next, WebAuthn: session.WebAuthn})
}

// Notices records changes to sign-in methods made while signing in.
// *auth.SignInMethods implements it.
type Notices interface {
	ChangeAs(ctx context.Context, subject string, added bool, method string, change func() error) error
}

// added makes change, which adds method to the state's account, through
// s.notices: recorded with the person and emailed to them. An account
// being created is not told of its own first second step.
func (s *Service) added(ctx context.Context, st state, method string, change func() error) error {
	if s.notices == nil || st.SignUp != "" {
		return change()
	}
	err := s.notices.ChangeAs(ctx, st.UserID, true, method, change)
	if errors.Is(err, auth.ErrAccountDisabled) {
		return ErrExpired
	}
	return err
}

// keyName names a new passkey or security key by its day; the web app
// words it in the person's language.
func (s *Service) keyName(passkey bool) string {
	if passkey {
		return "Passkey, " + s.now().Format("2006-01-02")
	}
	return "Security key, " + s.now().Format("2006-01-02")
}

func (s *Service) answer(st state, step Step) (Step, error) {
	sealed, err := s.sealer.seal(st)
	if err != nil {
		return Step{}, err
	}
	step.State = sealed
	return step, nil
}

func (s *Service) open(sealed string, allowed ...step) (state, error) {
	st, err := s.sealer.open(sealed, s.now())
	if err != nil {
		return state{}, ErrExpired
	}
	for _, a := range allowed {
		if st.Step == a {
			return st, nil
		}
	}
	return state{}, ErrInvalid
}

// zitadelError turns the client's errors into outcomes; wrong is what a
// refused check means at this step.
func (s *Service) zitadelError(err, wrong error) error {
	switch {
	case errors.Is(err, ErrLocked):
		return ErrLockedOut
	case errors.Is(err, ErrWrongSecret), errors.Is(err, ErrWrongCode):
		return wrong
	case errors.Is(err, ErrUnknownUser), errors.Is(err, ErrAuthRequest):
		if errors.Is(wrong, ErrFailed) {
			return ErrFailed
		}
		return ErrExpired
	}
	return err
}

// LimiterWarning logs that the limiter is failing, at most once a minute.
// The error names Redis, never a visitor.
func LimiterWarning(logger *slog.Logger) func(error) {
	var last atomic.Int64
	return func(err error) {
		now := time.Now().Unix()
		prev := last.Load()
		if now-prev < 60 || !last.CompareAndSwap(prev, now) {
			return
		}
		logger.Warn("sign-in rate limiting unavailable; tries are allowed", "error", err.Error())
	}
}
