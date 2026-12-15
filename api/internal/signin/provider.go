package signin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"
)

// Signing in with Google, Microsoft or Facebook (decision 0069, phase 5),
// through Zitadel's identity provider intents: Zitadel talks to the
// provider and hands back an intent, which signs in the account it is
// linked to, once. It is a first step, as a password is; the second is
// still asked for.
//
// An identity linked to no account is never matched to one by its
// address: some providers let an address be claimed without proving it.
// Its owner logs in to their account to connect it, or creates one.

// ProviderKind is a company people sign in with.
type ProviderKind string

// The kinds, as the API's SignInProvider names them.
const (
	Google    ProviderKind = "google"
	Microsoft ProviderKind = "microsoft"
	Facebook  ProviderKind = "facebook"
)

// Provider is an identity provider set up in Zitadel.
type Provider struct {
	ID   string
	Kind ProviderKind
}

// Intent is a visitor's answer from a provider. The token is secret.
type Intent struct{ ID, Token string }

// Identity is a provider's account, as an intent describes it.
type Identity struct {
	ProviderID string
	// ExternalID and UserName are the provider's.
	ExternalID string
	UserName   string
	// UserID is the Zitadel user it is linked to, if any.
	UserID        string
	Email         string
	EmailVerified bool
	GivenName     string
	FamilyName    string
}

// Link is a provider's account connected to a user.
type Link struct {
	ProviderID string
	ExternalID string
	UserName   string
	// Kind is empty for a provider no longer offered.
	Kind ProviderKind
}

// id names a link to the web app. Zitadel's provider ids hold no slash.
func (l Link) id() string { return l.ProviderID + "/" + l.ExternalID }

// Profile is what the page fills its form with for an identity linked to
// no account.
type Profile struct {
	Kind       ProviderKind
	Email      string
	GivenName  string
	FamilyName string
	SignUpOpen bool
}

// ErrAccountExists means the address, which the provider has verified is
// the visitor's, already has an account.
var ErrAccountExists = errors.New("signin: the visitor has an account")

// providers are those the instance lets people sign in with. Zitadel
// starts an intent whatever its "External IDP allowed" says (checked on
// v4.21.0), so this is what applies it.
func (s *Service) providers(ctx context.Context, settings Settings) ([]Provider, error) {
	if !settings.ProvidersAllowed {
		return nil, nil
	}
	return s.z.Providers(ctx)
}

// StartProvider starts signing in with a provider. It returns the state
// and the provider's address to send the visitor to.
func (s *Service) StartProvider(ctx context.Context, address, authRequestID string, kind ProviderKind, language string) (string, string, error) {
	if authRequestID == "" || len(authRequestID) > 200 || !validLanguage(language) {
		return "", "", ErrInvalid
	}
	if err := s.limitOne(ctx, "signin_address", address, AddressLimit); err != nil {
		return "", "", err
	}
	if _, err := s.z.AuthRequest(ctx, authRequestID); err != nil {
		return "", "", s.zitadelError(err, ErrExpired)
	}
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return "", "", s.zitadelError(err, ErrExpired)
	}
	list, err := s.providers(ctx, settings)
	if err != nil {
		return "", "", s.zitadelError(err, ErrExpired)
	}
	var provider *Provider
	for i := range list {
		if list[i].Kind == kind {
			provider = &list[i]
			break
		}
	}
	if provider == nil {
		return "", "", ErrInvalid
	}
	// Only the browser that started this holds the state with the attempt,
	// so a link with someone else's intent signs nobody in here.
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	attempt := base64.RawURLEncoding.EncodeToString(raw)
	back := s.origin + "/" + language + "/login/provider?"
	to, err := s.z.StartIntent(ctx, provider.ID,
		back+url.Values{"authRequest": {authRequestID}, "attempt": {attempt}}.Encode(),
		back+url.Values{"authRequest": {authRequestID}, "failed": {"1"}}.Encode())
	if err != nil {
		return "", "", s.zitadelError(err, ErrUnavailable)
	}
	sealed, err := s.sealer.seal(state{
		AuthRequest: authRequestID, Step: stepProvider, Provider: provider.ID, Kind: string(kind), Attempt: attempt,
		Expires: s.now().Add(Lifetime),
	})
	return sealed, to, err
}

// FinishProvider goes on once the provider sent the visitor back with an
// intent.
func (s *Service) FinishProvider(ctx context.Context, address, sealed, attempt string, in Intent) (Step, error) {
	st, err := s.open(sealed, stepProvider)
	if err != nil {
		return Step{}, err
	}
	if subtle.ConstantTimeCompare([]byte(st.Attempt), []byte(attempt)) != 1 {
		return Step{}, ErrExpired
	}
	if in.ID == "" || in.Token == "" {
		return Step{}, ErrInvalid
	}
	if err := s.limitOne(ctx, "signin_address", address, AddressLimit); err != nil {
		return Step{}, err
	}
	st.IntentID, st.IntentToken, st.Attempt = in.ID, in.Token, ""
	who, err := s.identity(ctx, st)
	if err != nil {
		return Step{}, err
	}
	st.Login = loginKey("provider " + who.ProviderID + " " + who.ExternalID)
	if err := s.limitOne(ctx, "signin_login", st.Login, LoginLimit); err != nil {
		return Step{}, err
	}
	if who.UserID != "" {
		return s.signInWith(ctx, st, who.UserID)
	}
	settings, err := s.z.Settings(ctx)
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	st.Step, st.Expires = stepUnlinked, s.now().Add(SignUpLifetime)
	return s.answer(st, Step{Next: NextProviderUnlinked, Profile: &Profile{
		Kind: ProviderKind(st.Kind), Email: who.Email, GivenName: who.GivenName, FamilyName: who.FamilyName,
		SignUpOpen: settings.RegisterAllowed,
	}})
}

// identity reads the state's intent, which must be the provider's the
// visitor chose.
func (s *Service) identity(ctx context.Context, st state) (Identity, error) {
	who, err := s.z.ReadIntent(ctx, Intent{ID: st.IntentID, Token: st.IntentToken})
	if err != nil {
		return Identity{}, s.zitadelError(err, ErrExpired)
	}
	if who.ProviderID != st.Provider || who.ExternalID == "" {
		return Identity{}, ErrExpired
	}
	return who, nil
}

// signInWith uses the state's intent to sign in the account it is linked
// to, and asks for the second step.
func (s *Service) signInWith(ctx context.Context, st state, userID string) (Step, error) {
	session, err := s.z.CreateIntentSession(ctx, userID, Intent{ID: st.IntentID, Token: st.IntentToken})
	if err != nil {
		return Step{}, s.zitadelError(err, ErrExpired)
	}
	return s.next(ctx, state{
		AuthRequest: st.AuthRequest, SessionID: session.ID, Token: session.Token, UserID: userID, Login: st.Login,
		Step: stepFirst, Expires: s.now().Add(Lifetime),
	}, session)
}

// StartConnect begins a sign-in, as Start does, that connects the state's
// provider account to the one signed in to, once it is complete.
func (s *Service) StartConnect(ctx context.Context, address, sealed, authRequestID, loginName string) (Step, error) {
	st, err := s.open(sealed, stepUnlinked)
	if err != nil {
		return Step{}, err
	}
	if st.AuthRequest != authRequestID {
		return Step{}, ErrExpired
	}
	return s.start(ctx, address, loginName, state{
		AuthRequest: authRequestID, Provider: st.Provider, Kind: st.Kind, IntentID: st.IntentID, IntentToken: st.IntentToken, Connect: true,
	})
}

// connect links the state's identity to its account.
func (s *Service) connect(ctx context.Context, st state) error {
	who, err := s.identity(ctx, st)
	if err != nil {
		return err
	}
	switch who.UserID {
	case "":
	case st.UserID:
		return nil
	default:
		return ErrExpired // connected to another account meanwhile
	}
	if err := s.added(ctx, st, string(st.Kind), func() error { return s.z.AddLink(ctx, st.UserID, who.link()) }); err != nil {
		return s.zitadelError(err, ErrExpired)
	}
	return nil
}

func (i Identity) link() Link {
	name := i.UserName
	if name == "" {
		name = i.Email
	}
	if name == "" {
		name = i.ExternalID
	}
	return Link{ProviderID: i.ProviderID, ExternalID: i.ExternalID, UserName: name}
}

// StartProviderSignUp creates an account connected to the state's
// identity: at once for the address the provider verified, and otherwise
// once a code emailed to it comes back. It may be asked again for another
// code.
func (s *Service) StartProviderSignUp(ctx context.Context, address, sealed, invitation string, n NewAccount) (Step, error) {
	st, err := s.open(sealed, stepUnlinked, stepProviderSignUp)
	if err != nil {
		return Step{}, err
	}
	n.Email = strings.TrimSpace(n.Email)
	n.GivenName, n.FamilyName = strings.TrimSpace(n.GivenName), strings.TrimSpace(n.FamilyName)
	if !n.valid() {
		return Step{}, ErrInvalid
	}
	login := loginKey(n.Email)
	if err := s.limit(ctx, address, login); err != nil {
		return Step{}, err
	}
	st.Invitation = invitation
	if err := s.mayCreate(ctx, st.AuthRequest, invitation, n.Email); err != nil {
		return Step{}, err
	}
	who, err := s.identity(ctx, st)
	if err != nil {
		return Step{}, err
	}
	if who.UserID != "" {
		return Step{}, ErrExpired
	}
	st.Login = login
	if who.EmailVerified && ProviderKind(st.Kind) == Google && strings.EqualFold(who.Email, n.Email) {
		step, err := s.createWith(ctx, st, who, n)
		if errors.Is(err, ErrUserExists) {
			return Step{}, ErrAccountExists
		}
		return step, err
	}
	if s.signUps == nil {
		return Step{}, ErrNoMail
	}
	if err := s.limitSignUp(ctx, address, login); err != nil {
		return Step{}, err
	}
	began := time.Now()
	id, err := s.keepSignUp(ctx, n)
	s.atLeast(ctx, began, resetFloor)
	if err != nil {
		return Step{}, err
	}
	st.SignUp, st.Step, st.Expires = id.String(), stepProviderSignUp, s.now().Add(SignUpLifetime)
	return s.answer(st, Step{Next: NextEmailCode})
}

// ProviderSignUpCode checks the emailed code and creates the account.
func (s *Service) ProviderSignUpCode(ctx context.Context, address, sealed, code string) (Step, error) {
	st, id, err := s.openSignUp(sealed, stepProviderSignUp)
	if err != nil {
		return Step{}, err
	}
	if err := s.limit(ctx, address, st.Login); err != nil {
		return Step{}, err
	}
	// Read first, so that a failure here costs no try.
	open, err := s.signUpOpen(ctx, st.AuthRequest)
	if err != nil {
		return Step{}, err
	}
	who, err := s.identity(ctx, st)
	if err != nil {
		return Step{}, err
	}
	right, err := s.signUps.Try(ctx, id, code)
	if err != nil {
		return Step{}, err
	}
	if !right {
		return Step{}, ErrCode
	}
	up, err := s.signUps.Verified(ctx, id)
	if err != nil {
		return Step{}, err
	}
	if err := s.openTo(ctx, open, st.Invitation, up.Email); err != nil {
		return Step{}, err
	}
	step, err := s.createWith(ctx, st, who, up.NewAccount)
	if errors.Is(err, ErrUserExists) {
		return Step{}, ErrExpired // created since the code was sent
	}
	if err != nil {
		return Step{}, err
	}
	return step, s.signUps.Finish(ctx, id)
}

// createWith creates an account with no password, linked to the identity,
// and signs in to it.
func (s *Service) createWith(ctx context.Context, st state, who Identity, n NewAccount) (Step, error) {
	link := who.link()
	userID, err := s.z.CreateUser(ctx, n, "", &link)
	if errors.Is(err, ErrUserExists) {
		return Step{}, err
	}
	if err != nil {
		return Step{}, s.zitadelError(err, ErrUnavailable)
	}
	s.recordTerms(ctx, userID, n)
	return s.signInWith(ctx, st, userID)
}

// limitSignUp counts one emailed code.
func (s *Service) limitSignUp(ctx context.Context, address, login string) error {
	if err := s.limitOne(ctx, "signin_sign_up_address", address, SignUpAddressLimit); err != nil {
		return err
	}
	return s.limitOne(ctx, "signin_sign_up", login, SignUpLimit)
}
