package signin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// Creating an account (decision 0069, phase 4): name and email address,
// a code emailed to it, then a password. Zitadel hears of the account only
// once the code is right, so an address nobody proved holds no account,
// and a password is never kept between steps. An address that already has
// an account gets the same answer here and a different email.

// SignUpLifetime is how long an emailed code works, and how long the
// visitor then has to choose a password, at most.
const SignUpLifetime = 30 * time.Minute

// Limits on sign-ups, on top of AddressLimit and LoginLimit. Each sends an
// email.
var (
	// SignUpLimit applies to each email address.
	SignUpLimit = ratelimit.Limit{Rate: 5, Burst: 5, Period: time.Hour}
	// SignUpAddressLimit applies to each visitor address.
	SignUpAddressLimit = ratelimit.Limit{Rate: 20, Burst: 20, Period: time.Hour}
)

var (
	// ErrSignUpClosed means Zitadel's "Register allowed" is off.
	ErrSignUpClosed = errors.New("signin: sign-up is closed")
	// ErrUserExists means Zitadel has an account with that login name.
	ErrUserExists = errors.New("signin: user exists")
)

// NewAccount is an account being created.
type NewAccount struct {
	Email      string `json:"e"`
	GivenName  string `json:"g"`
	FamilyName string `json:"f"`
	Language   string `json:"l"`
	// Terms is the date of the legal pages the person agreed to before
	// asking (decision 0074), kept with the account once it exists.
	Terms string `json:"t,omitempty"`
}

// termsVersion is the shape of NewAccount.Terms: the legal pages' date.
var termsVersion = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// Terms keeps who agreed to which version of the legal pages.
// *auth.TermsRecords implements it.
type Terms interface {
	// Accepted records that the account with this Zitadel id, just
	// created, agreed to the pages dated version at at.
	Accepted(ctx context.Context, subject, displayName, language, version string, at time.Time) error
}

// recordTerms keeps the agreement of an account Zitadel has just created.
// The account exists whatever happens here, so a failure is logged, and
// the sign-in goes on: refusing now would leave an account its owner
// could not finish making. Nothing personal is logged.
func (s *Service) recordTerms(ctx context.Context, userID string, n NewAccount) {
	if s.terms == nil {
		return
	}
	name := strings.TrimSpace(n.GivenName + " " + n.FamilyName)
	if err := s.terms.Accepted(ctx, userID, name, n.Language, n.Terms, s.now()); err != nil {
		slog.ErrorContext(ctx, "signin: recording the terms an account agreed to failed", "error", err.Error())
	}
}

// Invitations knows who was invited to a team. *tenants.Service implements
// it.
type Invitations interface {
	// Invited reports whether the token is of an invitation to this
	// address that can be accepted.
	Invited(ctx context.Context, token, email string) (bool, error)
}

// SignUp is a NewAccount waiting for its code.
type SignUp struct {
	NewAccount
	// Code is the emailed code. Secret.
	Code string `json:"c,omitempty"`
	// Existing: the address already has an account, so its email says so
	// and there is no code.
	Existing bool `json:"x,omitempty"`
	// For is the Zitadel id of the account whose address this is to
	// become (profile.go); "" when an account is being created.
	For string `json:"u,omitempty"`
}

// SignUps keeps sign-ups until their account exists. *SignUpStore
// implements it.
type SignUps interface {
	// Start keeps a sign-up until expires and queues its email.
	Start(ctx context.Context, s SignUp, expires time.Time) (uuid.UUID, error)
	// Try counts one try at the code and says whether it is right
	// (ErrExpired when the sign-up ran out, of time or of tries).
	Try(ctx context.Context, id uuid.UUID, code string) (bool, error)
	// Verified is a sign-up whose code was right (ErrExpired if not).
	Verified(ctx context.Context, id uuid.UUID) (SignUp, error)
	// Finish forgets a sign-up whose account exists.
	Finish(ctx context.Context, id uuid.UUID) error
}

// Request is what a visitor came to the sign-in page for.
type Request struct {
	// Create: to create an account.
	Create bool
	// SignUpOpen: anyone may create one.
	SignUpOpen bool
	// Providers they may sign in with.
	Providers []Provider
}

// ReadRequest reads what Zitadel's auth request asks for.
func (s *Service) ReadRequest(ctx context.Context, address, authRequestID string) (Request, error) {
	if authRequestID == "" || len(authRequestID) > 200 {
		return Request{}, ErrInvalid
	}
	if err := s.limitOne(ctx, "signin_request", address, AddressLimit); err != nil {
		return Request{}, err
	}
	create, err := s.z.AuthRequest(ctx, authRequestID)
	if err != nil {
		return Request{}, s.zitadelError(err, ErrExpired)
	}
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return Request{}, s.zitadelError(err, ErrExpired)
	}
	providers, err := s.providers(ctx, settings)
	if err != nil {
		return Request{}, s.zitadelError(err, ErrExpired)
	}
	return Request{Create: create, SignUpOpen: settings.RegisterAllowed, Providers: providers}, nil
}

// mayCreate: Zitadel still waits for the sign-in, and sign-up is open or
// the address was invited (the invitation's token, "" without one).
func (s *Service) mayCreate(ctx context.Context, authRequestID, invitation, email string) error {
	open, err := s.signUpOpen(ctx, authRequestID)
	if err != nil {
		return err
	}
	return s.openTo(ctx, open, invitation, email)
}

// signUpOpen reports whether anyone may create an account, while Zitadel
// still waits for the sign-in. Zitadel creates accounts for the login
// client whatever its "Register allowed" says (checked on v4.21.0), so
// this is what applies it.
func (s *Service) signUpOpen(ctx context.Context, authRequestID string) (bool, error) {
	if _, err := s.z.AuthRequest(ctx, authRequestID); err != nil {
		return false, s.zitadelError(err, ErrExpired)
	}
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return false, s.zitadelError(err, ErrExpired)
	}
	return settings.RegisterAllowed, nil
}

// openTo is nil when sign-up is open, or the address was invited. Without
// the invitation's token nobody learns whether an address was.
func (s *Service) openTo(ctx context.Context, open bool, invitation, email string) error {
	if open {
		return nil
	}
	if invitation == "" || s.invitations == nil {
		return ErrSignUpClosed
	}
	invited, err := s.invitations.Invited(ctx, invitation, email)
	if err != nil {
		return err
	}
	if !invited {
		return ErrSignUpClosed
	}
	return nil
}

// StartSignUp emails a code to the address, or, when it has an account,
// an email saying so; the answer is the same. It returns the state.
// invitation is the token of one, or "".
func (s *Service) StartSignUp(ctx context.Context, address, authRequestID, invitation string, n NewAccount) (string, error) {
	n.Email = strings.TrimSpace(n.Email)
	n.GivenName, n.FamilyName = strings.TrimSpace(n.GivenName), strings.TrimSpace(n.FamilyName)
	if authRequestID == "" || len(authRequestID) > 200 || !n.valid() {
		return "", ErrInvalid
	}
	if s.signUps == nil {
		return "", ErrNoMail
	}
	login := loginKey(n.Email)
	if err := s.limit(ctx, address, login); err != nil {
		return "", err
	}
	if err := s.mayCreate(ctx, authRequestID, invitation, n.Email); err != nil {
		return "", err
	}
	if err := s.limitSignUp(ctx, address, login); err != nil {
		return "", err
	}
	began := time.Now()
	id, err := s.keepSignUp(ctx, n)
	s.atLeast(ctx, began, resetFloor)
	if err != nil {
		return "", err
	}
	return s.sealer.seal(state{
		AuthRequest: authRequestID, Login: login, SignUp: id.String(), Invitation: invitation, Step: stepSignUp,
		Expires: s.now().Add(SignUpLifetime),
	})
}

func (s *Service) keepSignUp(ctx context.Context, n NewAccount) (uuid.UUID, error) {
	up := SignUp{NewAccount: n}
	_, err := s.z.FindUser(ctx, n.Email)
	switch {
	case err == nil:
		up.Existing = true
	case errors.Is(err, ErrUnknownUser):
		if up.Code, err = newCode(); err != nil {
			return uuid.Nil, err
		}
	default:
		return uuid.Nil, err
	}
	return s.signUps.Start(ctx, up, s.now().Add(SignUpLifetime))
}

// newCode is six random digits.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// SignUpCode checks the emailed code. It returns the state for the
// password, and what one must have.
func (s *Service) SignUpCode(ctx context.Context, address, sealed, code string) (string, PasswordRules, error) {
	st, id, err := s.openSignUp(sealed, stepSignUp)
	if err != nil {
		return "", PasswordRules{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return "", PasswordRules{}, err
	}
	// Read first, so that a failure here costs no try.
	rules, err := s.z.PasswordRules(ctx)
	if err != nil {
		return "", PasswordRules{}, s.zitadelError(err, ErrUnavailable)
	}
	right, err := s.signUps.Try(ctx, id, code)
	if err != nil {
		return "", PasswordRules{}, err
	}
	if !right {
		return "", PasswordRules{}, ErrCode
	}
	st.Step = stepSignUpPassword
	out, err := s.sealer.seal(st)
	return out, rules, err
}

// FinishSignUp creates the account and goes on signing in.
func (s *Service) FinishSignUp(ctx context.Context, address, sealed, password string) (Step, error) {
	st, id, err := s.openSignUp(sealed, stepSignUpPassword)
	if err != nil {
		return Step{}, err
	}
	if password == "" || len(password) > 1000 {
		return Step{}, ErrInvalid
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	up, err := s.signUps.Verified(ctx, id)
	if err != nil {
		return Step{}, err
	}
	if err := s.mayCreate(ctx, st.AuthRequest, st.Invitation, up.Email); err != nil {
		return Step{}, err
	}
	userID, err := s.z.CreateUser(ctx, up.NewAccount, password, nil)
	if errors.Is(err, ErrUserExists) {
		// Created since the code was sent, in another tab perhaps: they
		// log in instead.
		return Step{}, ErrExpired
	}
	if err != nil {
		return Step{}, s.zitadelError(err, ErrUnavailable)
	}
	s.recordTerms(ctx, userID, up.NewAccount)
	if err := s.signUps.Finish(ctx, id); err != nil {
		return Step{}, err
	}
	session, err := s.z.CreateUserSession(ctx, userID)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	if session, err = s.z.Check(ctx, session, Factor{Password: password}, nil); err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	return s.next(ctx, state{
		AuthRequest: st.AuthRequest, SessionID: session.ID, Token: session.Token, UserID: userID, Login: st.Login,
		Step: stepFirst, Expires: s.now().Add(Lifetime),
	}, session)
}

func (s *Service) openSignUp(sealed string, at step) (state, uuid.UUID, error) {
	st, err := s.open(sealed, at)
	if err != nil {
		return state{}, uuid.Nil, err
	}
	if s.signUps == nil {
		return state{}, uuid.Nil, ErrNoMail
	}
	id, err := uuid.Parse(st.SignUp)
	if err != nil {
		return state{}, uuid.Nil, ErrExpired
	}
	return st, id, nil
}

func (n NewAccount) valid() bool {
	return validEmail(n.Email) && validName(n.GivenName) && validName(n.FamilyName) && validLanguage(n.Language) && termsVersion.MatchString(n.Terms)
}

// validEmail: a bare address, as a login name must be.
func validEmail(v string) bool {
	if !validLoginName(v) {
		return false
	}
	a, err := mail.ParseAddress(v)
	return err == nil && a.Address == v
}

func validName(v string) bool {
	if v == "" || !utf8.ValidString(v) || utf8.RuneCountInString(v) > 100 {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
