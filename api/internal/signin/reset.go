package signin

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

// A forgotten password (decision 0069, phase 3): Writ emails a link, and
// the person chooses a new password with it. The link carries Zitadel's
// code for the account, sealed: nothing else lets anyone send Zitadel a
// code through Writ, so one cannot be guessed here. It signs nobody in.

// ResetLifetime is how long a link works, as long as Zitadel's code does
// (its default, an hour).
const ResetLifetime = time.Hour

// resetFloor is the least time RequestReset takes, so that it answers an
// address with an account no slower than one without.
const resetFloor = 800 * time.Millisecond

// ResetLimit is how many links one login name may ask for, whether or not
// it has an account.
var ResetLimit = ratelimit.Limit{Rate: 5, Burst: 5, Period: time.Hour}

var (
	// ErrPasswordRules means a new password does not meet Zitadel's rules.
	ErrPasswordRules = errors.New("signin: password not accepted")
	// ErrNoMail means this server cannot email a link.
	ErrNoMail = errors.New("signin: no email set up")
)

// PasswordRules are what Zitadel requires of a new password.
type PasswordRules struct {
	MinLength                            int
	Uppercase, Lowercase, Number, Symbol bool
}

// Found is the account a login name belongs to.
type Found struct {
	ID string
	// Email is its address, if Zitadel has verified it.
	Email string
	// Active: not locked, deactivated or deleted.
	Active bool
}

// Resets is Writ's side of a reset: the emails and the record. *ResetStore
// implements it.
type Resets interface {
	// SendLink queues the email with the link for an account.
	SendLink(ctx context.Context, account Found, language, token string) error
	// Reset runs change, which sets the password, records it and queues
	// the email that says so. change's error is returned as it is.
	Reset(ctx context.Context, subject, language string, change func() error) error
}

// RequestReset emails a link to choose a new password when loginName is
// an active account with a password and a verified address. Nothing says
// when it is not.
func (s *Service) RequestReset(ctx context.Context, address, loginName, language string) error {
	loginName = strings.TrimSpace(loginName)
	if !validLoginName(loginName) || !validLanguage(language) {
		return ErrInvalid
	}
	if s.resets == nil {
		return ErrNoMail
	}
	login := loginKey(loginName)
	if err := s.limit(ctx, address, login); err != nil {
		return err
	}
	if err := s.limitOne(ctx, "signin_reset", login, ResetLimit); err != nil {
		return err
	}
	began := time.Now()
	err := s.sendLink(ctx, loginName, language)
	s.atLeast(ctx, began, resetFloor)
	return err
}

// atLeast waits until floor, and a little more, has passed since began.
func (s *Service) atLeast(ctx context.Context, began time.Time, floor time.Duration) {
	floor += time.Duration(rand.Int64N(int64(200 * time.Millisecond))) //nolint:gosec // a delay, not a secret
	if rest := floor - time.Since(began); rest > 0 {
		s.sleep(ctx, rest)
	}
}

func (s *Service) sendLink(ctx context.Context, loginName, language string) error {
	found, err := s.z.FindUser(ctx, loginName)
	if errors.Is(err, ErrUnknownUser) {
		return nil
	}
	if err != nil {
		return err
	}
	if !found.Active || found.Email == "" {
		return nil
	}
	methods, err := s.z.Methods(ctx, found.ID)
	if err != nil {
		return s.zitadelError(err, ErrUnavailable)
	}
	if !has(methods, methodPassword) {
		// An account with only a passkey has no password to forget.
		return nil
	}
	code, err := s.z.PasswordResetCode(ctx, found.ID)
	if err != nil {
		return err
	}
	token, err := s.sealer.seal(state{
		Step: stepReset, UserID: found.ID, Code: code, Login: loginKey("reset/" + found.ID), Expires: s.now().Add(ResetLifetime),
	})
	if err != nil {
		return err
	}
	return s.resets.SendLink(ctx, found, language, token)
}

// CheckReset opens a link and says what a new password must have.
func (s *Service) CheckReset(ctx context.Context, address, token string) (PasswordRules, error) {
	st, err := s.openReset(token)
	if err != nil {
		return PasswordRules{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return PasswordRules{}, err
	}
	rules, err := s.z.PasswordRules(ctx)
	if err != nil {
		return PasswordRules{}, s.zitadelError(err, ErrUnavailable)
	}
	return rules, nil
}

// ResetPassword sets a new password with a link.
func (s *Service) ResetPassword(ctx context.Context, address, token, password, language string) error {
	st, err := s.openReset(token)
	if err != nil {
		return err
	}
	if password == "" || len(password) > 1000 || !validLanguage(language) {
		return ErrInvalid
	}
	if s.resets == nil {
		return ErrNoMail
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return err
	}
	return s.resets.Reset(ctx, st.UserID, language, func() error {
		if err := s.z.ResetPassword(ctx, st.UserID, st.Code, password); err != nil {
			return s.zitadelError(err, ErrExpired)
		}
		return nil
	})
}

// openReset opens a link's token; anything else sealed is not one.
func (s *Service) openReset(token string) (state, error) {
	st, err := s.open(token, stepReset)
	if err != nil {
		return state{}, ErrExpired
	}
	return st, nil
}

func validLanguage(l string) bool { return l == "en" || l == "fr" }
