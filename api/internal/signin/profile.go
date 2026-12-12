package signin

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A signed-in person's own name and address, on their profile page.
// Zitadel keeps both; Writ keeps a copy (users.display_name and email),
// changed here at once rather than at the next profile sync.
//
// A new address is proved as a sign-up's is (signup.go): a six-digit code
// emailed to it, kept in sign_ups, and Zitadel hears of the address only
// once the code is right. An address that already has an account gets an
// email saying so, and the same answer. Changing the address also needs
// the person to confirm who they are first (account.go), as changing a
// sign-in method does: whoever holds the address can reset the password.

// Profiles keeps Writ's copy of people's names and addresses.
// *ProfileStore implements it.
type Profiles interface {
	// Rename stores the name Zitadel was just given.
	Rename(ctx context.Context, userID uuid.UUID, name string) error
	// ChangeEmail runs change, which gives Zitadel the address, and
	// records it: Writ's copy, a security event and an email to the old
	// address, in language. Nothing is recorded if change fails.
	ChangeEmail(ctx context.Context, userID uuid.UUID, email, language string, change func() error) error
}

// MyProfile reads the person's name and address from Zitadel.
func (s *Service) MyProfile(ctx context.Context, who Account) (UserProfile, error) {
	if who.Subject == "" {
		return UserProfile{}, ErrInvalid
	}
	p, err := s.z.Profile(ctx, who.Subject)
	if err != nil {
		return UserProfile{}, s.zitadelError(err, ErrUnavailable)
	}
	return p, nil
}

// Rename changes the person's name.
func (s *Service) Rename(ctx context.Context, who Account, given, family string) (UserProfile, error) {
	given, family = strings.TrimSpace(given), strings.TrimSpace(family)
	if who.Subject == "" || !validName(given) || !validName(family) {
		return UserProfile{}, ErrInvalid
	}
	if s.profiles == nil {
		return UserProfile{}, ErrUnavailable
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return UserProfile{}, err
	}
	if err := s.z.UpdateUser(ctx, who.Subject, UserUpdate{GivenName: given, FamilyName: family}); err != nil {
		return UserProfile{}, s.zitadelError(err, ErrInvalid)
	}
	// Zitadel has it: were this to fail, the next profile sync would
	// bring it.
	if err := s.profiles.Rename(ctx, who.ID, given+" "+family); err != nil {
		return UserProfile{}, err
	}
	return s.MyProfile(ctx, who)
}

// StartEmailChange emails a code to the new address, once the person has
// confirmed who they are (sealed). It returns the state for the code.
func (s *Service) StartEmailChange(ctx context.Context, who Account, sealed, email, language string) (string, error) {
	email = strings.TrimSpace(email)
	if !validEmail(email) || !validLanguage(language) {
		return "", ErrInvalid
	}
	if s.signUps == nil || s.profiles == nil {
		return "", ErrNoMail
	}
	if _, err := s.openFor(who, sealed, stepConfirmed, stepAdding); err != nil {
		return "", err
	}
	login := loginKey(email)
	if err := s.limitAccount(ctx, who); err != nil {
		return "", err
	}
	if err := s.limitOne(ctx, "signin_sign_up", login, SignUpLimit); err != nil {
		return "", err
	}
	now, err := s.MyProfile(ctx, who)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(now.Email, email) {
		return "", ErrInvalid
	}
	began := time.Now()
	id, err := s.keepEmailChange(ctx, who, email, language)
	s.atLeast(ctx, began, resetFloor)
	if err != nil {
		return "", err
	}
	return s.sealer.seal(state{
		UserID: who.Subject, Login: login, SignUp: id.String(), Step: stepEmail, Expires: s.now().Add(SignUpLifetime),
	})
}

func (s *Service) keepEmailChange(ctx context.Context, who Account, email, language string) (uuid.UUID, error) {
	up := SignUp{NewAccount: NewAccount{Email: email, Language: language}, For: who.Subject}
	_, err := s.z.FindUser(ctx, email)
	switch {
	case err == nil:
		up.Existing = true
	case errors.Is(err, ErrUnknownUser):
		if up.Code, err = newCode(); err != nil {
			return uuid.Nil, err
		}
	default:
		return uuid.Nil, s.zitadelError(err, ErrUnavailable)
	}
	return s.signUps.Start(ctx, up, s.now().Add(SignUpLifetime))
}

// FinishEmailChange checks the emailed code and changes the address. A
// login name that was the old address becomes the new one, so that the
// old address no longer signs anyone in.
func (s *Service) FinishEmailChange(ctx context.Context, who Account, sealed, code string) error {
	if code == "" || len(code) > 20 {
		return ErrInvalid
	}
	st, err := s.openFor(who, sealed, stepEmail)
	if err != nil {
		return err
	}
	if s.signUps == nil || s.profiles == nil {
		return ErrNoMail
	}
	id, err := uuid.Parse(st.SignUp)
	if err != nil {
		return ErrExpired
	}
	if err := s.limitAccount(ctx, who); err != nil {
		return err
	}
	right, err := s.signUps.Try(ctx, id, code)
	if err != nil {
		return err
	}
	if !right {
		return ErrCode
	}
	up, err := s.signUps.Verified(ctx, id)
	if err != nil {
		return err
	}
	if up.For != who.Subject {
		return ErrExpired
	}
	now, err := s.MyProfile(ctx, who)
	if err != nil {
		return err
	}
	update := UserUpdate{Email: up.Email}
	if now.Email != "" && strings.EqualFold(now.Username, now.Email) {
		update.Username = up.Email
	}
	err = s.profiles.ChangeEmail(ctx, who.ID, up.Email, up.Language, func() error {
		err := s.z.UpdateUser(ctx, who.Subject, update)
		if errors.Is(err, ErrUserExists) {
			// Taken since the code was sent.
			return ErrExpired
		}
		if err != nil {
			return s.zitadelError(err, ErrInvalid)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.signUps.Finish(ctx, id)
}
