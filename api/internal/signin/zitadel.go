package signin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Zitadel is what the sign-in needs from Zitadel's Session, User, Settings
// and OIDC services, called as the login client (IAM_LOGIN_CLIENT). REST
// implements it; tests use a fake.
type Zitadel interface {
	// AuthRequest checks that an OIDC auth request exists and is waiting
	// for a login UI, and says whether it asks for a new account
	// (prompt=create).
	AuthRequest(ctx context.Context, id string) (create bool, err error)
	// CreateSession starts a session for the login name, checking only that
	// the user exists (ErrUnknownUser if not). With domain, it also asks for
	// a WebAuthn challenge, with user verification when verify is true.
	CreateSession(ctx context.Context, loginName string, challenge *Challenge) (Session, error)
	// Check checks one factor on the session and returns its new token.
	// With challenge, it also asks for a WebAuthn challenge.
	Check(ctx context.Context, s Session, check Factor, challenge *Challenge) (Session, error)
	// Factors reads what the session has verified.
	Factors(ctx context.Context, s Session) (Factors, error)
	// Methods lists the user's sign-in methods (AUTHENTICATION_METHOD_TYPE_*).
	Methods(ctx context.Context, userID string) ([]string, error)
	// Settings reads the instance's login settings.
	Settings(ctx context.Context) (Settings, error)
	// Finish links the session to the auth request (CreateCallback) and
	// returns the URL to send the browser to.
	Finish(ctx context.Context, authRequestID string, s Session) (string, error)

	// AddTOTP starts an authenticator app for the user: its otpauth link
	// and secret. Adding again replaces one never verified.
	AddTOTP(ctx context.Context, userID string) (uri, secret string, err error)
	// VerifyTOTP finishes adding the app with its first code
	// (ErrWrongCode if it is not right).
	VerifyTOTP(ctx context.Context, userID, code string) error
	// StartWebAuthn starts registering a passkey (passkey true) or a
	// security key on domain: its id and the options for
	// navigator.credentials.create.
	StartWebAuthn(ctx context.Context, userID, domain string, passkey bool) (id string, options map[string]any, err error)
	// FinishWebAuthn verifies the browser's new credential and names it
	// (ErrWrongSecret if Zitadel refuses it).
	FinishWebAuthn(ctx context.Context, userID, id string, passkey bool, credential map[string]any, name string) error

	// CreateUserSession starts a session for the user with this id.
	CreateUserSession(ctx context.Context, userID string) (Session, error)
	// Registered lists the user's passkeys, security keys and
	// authenticator app that are ready to use.
	Registered(ctx context.Context, userID string) (Registered, error)
	// RemoveMethod removes the passkey, security key or provider's account
	// with the id, or the authenticator app.
	RemoveMethod(ctx context.Context, userID string, method Method, id string) error

	// FindUser finds the account with a login name (ErrUnknownUser if
	// none).
	FindUser(ctx context.Context, loginName string) (Found, error)
	// PasswordRules reads what a new password must have.
	PasswordRules(ctx context.Context) (PasswordRules, error)
	// PasswordResetCode makes a code that lets the user's password be set
	// once; it replaces any before it. Secret.
	PasswordResetCode(ctx context.Context, userID string) (string, error)
	// ResetPassword sets the password with such a code (ErrWrongCode,
	// ErrPasswordRules).
	ResetPassword(ctx context.Context, userID, code, password string) error

	// CreateUser creates an account with a verified address and returns
	// its id (ErrUserExists, ErrPasswordRules). It has a password, or with
	// none is linked to a provider's account.
	CreateUser(ctx context.Context, n NewAccount, password string, link *Link) (string, error)

	// Providers lists the providers people may sign in with, those Writ
	// knows, at most one of each kind.
	Providers(ctx context.Context) ([]Provider, error)
	// StartIntent starts a sign-in with a provider: the address to send
	// the visitor to. They come back to success or failure.
	StartIntent(ctx context.Context, providerID, success, failure string) (string, error)
	// ReadIntent reads what the provider answered (ErrAuthRequest for an
	// intent that is unknown, unfinished or used).
	ReadIntent(ctx context.Context, in Intent) (Identity, error)
	// CreateIntentSession starts a session for the user with their
	// provider's answer, which works once.
	CreateIntentSession(ctx context.Context, userID string, in Intent) (Session, error)
	// AddLink connects a provider's account to the user.
	AddLink(ctx context.Context, userID string, l Link) error
	// Profile reads a user's name, login name and verified address.
	Profile(ctx context.Context, userID string) (UserProfile, error)
	// UpdateUser changes what u sets of a user's name, verified address
	// and login name (ErrUserExists when the login name is taken).
	UpdateUser(ctx context.Context, userID string, u UserUpdate) error
	// DeactivateUser stops the user signing in, for good as far as Writ
	// is concerned; a user already inactive is no error.
	DeactivateUser(ctx context.Context, userID string) error
}

// UserProfile is a user's name and address at Zitadel.
type UserProfile struct {
	GivenName, FamilyName string
	// Username is the login name.
	Username string
	// Email is the verified address, or "".
	Email string
}

// UserUpdate is what changes of a user; what is empty stays as it is. A
// name is both names or neither, and an address is set as verified.
type UserUpdate struct {
	GivenName, FamilyName string
	Email                 string
	Username              string
}

// Key is a passkey or a security key, as Zitadel names it.
type Key struct{ ID, Name string }

// Registered are a user's second steps, and the providers' accounts
// connected to theirs.
type Registered struct {
	Passkeys     []Key
	SecurityKeys []Key
	App          bool
	Links        []Link
}

// Session is a Zitadel session and its latest token.
type Session struct {
	ID    string
	Token string
	// WebAuthn holds the options for navigator.credentials.get when a
	// challenge was asked for.
	WebAuthn map[string]any
}

// Challenge asks Zitadel for a WebAuthn challenge on domain.
type Challenge struct {
	Domain string
	// Verify asks the authenticator to verify the user (a passkey); a
	// security key after a password does not need to.
	Verify bool
}

// Factor is one check: exactly one field is set.
type Factor struct {
	Password string
	TOTP     string
	// WebAuthn is the browser's PublicKeyCredential, in WebAuthn's JSON form.
	WebAuthn map[string]any
}

// Factors are what a session has verified, and when.
type Factors struct {
	UserID       string
	Password     time.Time
	TOTP         time.Time
	WebAuthn     time.Time
	UserVerified bool
	OTPEmail     time.Time
	OTPSMS       time.Time
	Intent       time.Time
}

// Settings are the parts of Zitadel's login settings the sign-in applies.
type Settings struct {
	ForceMFA          bool
	ForceMFALocalOnly bool
	PasswordCheck     time.Duration
	SecondFactorCheck time.Duration
	MultiFactorCheck  time.Duration
	ProviderCheck     time.Duration
	// ProvidersAllowed says whether people may sign in with a provider.
	ProvidersAllowed bool
	// PasskeysAllowed, TOTPAllowed and U2FAllowed say which steps an
	// account may add.
	PasskeysAllowed bool
	TOTPAllowed     bool
	U2FAllowed      bool
	// RegisterAllowed says whether anyone may create an account.
	RegisterAllowed bool
}

// Errors Zitadel's answers are sorted into.
var (
	// ErrUnknownUser: no user has that login name.
	ErrUnknownUser = errors.New("signin: unknown user")
	// ErrWrongSecret: a password or a passkey that does not match.
	ErrWrongSecret = errors.New("signin: wrong password or credential")
	// ErrWrongCode: an authenticator app code that does not match.
	ErrWrongCode = errors.New("signin: wrong code")
	// ErrLocked: the user is locked (too many failures) or not active.
	ErrLocked = errors.New("signin: user locked or inactive")
	// ErrAuthRequest: the auth request does not exist or is already used.
	ErrAuthRequest = errors.New("signin: unknown or finished auth request")
	// ErrUnavailable: Zitadel cannot be reached or refused the login
	// client itself.
	ErrUnavailable = errors.New("signin: Zitadel unavailable")
)

// REST calls Zitadel's v2 REST API with the login client's token.
type REST struct {
	base   string
	token  string
	client *http.Client
}

// NewREST returns a client for the Zitadel at issuer (OIDC_ISSUER).
func NewREST(issuer, token string, client *http.Client) *REST {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &REST{base: strings.TrimRight(issuer, "/"), token: token, client: client}
}

type zError struct {
	status  int
	message string
}

func (e *zError) Error() string { return fmt.Sprintf("zitadel: %d %s", e.status, e.message) }

func (z *REST) call(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, z.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+z.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := z.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		return &zError{status: resp.StatusCode, message: e.Message}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// classify turns Zitadel's refusal of a check into one of the errors above.
// The messages carry Zitadel's error IDs, seen on v4.21.0
// (infra/zitadel/local/session-check.py): "Errors.User.NotActive
// (SESSION-Gj4ko)" for a locked user, "Invalid code (EVENT-8isk2)" for an
// authenticator code, "Password is invalid (COMMAND-3M0fs)".
func classify(err error, wrong error) error {
	var z *zError
	if !errors.As(err, &z) {
		return err
	}
	switch {
	case strings.Contains(z.message, "NotActive") || strings.Contains(z.message, "Locked"):
		return ErrLocked
	case z.status == http.StatusNotFound:
		return ErrUnknownUser
	case z.status == http.StatusBadRequest || z.status == http.StatusPreconditionFailed:
		return wrong
	case z.status == http.StatusUnauthorized || z.status == http.StatusForbidden || z.status >= 500:
		return fmt.Errorf("%w: %w", ErrUnavailable, z)
	}
	return z
}

// AuthRequest implements Zitadel: GET /v2/oidc/auth_requests/{id}.
func (z *REST) AuthRequest(ctx context.Context, id string) (bool, error) {
	var a struct {
		AuthRequest struct {
			Prompt []string `json:"prompt"`
		} `json:"authRequest"`
	}
	err := z.call(ctx, http.MethodGet, "/v2/oidc/auth_requests/"+url.PathEscape(id), nil, &a)
	if err == nil {
		return has(a.AuthRequest.Prompt, "PROMPT_CREATE"), nil
	}
	var ze *zError
	if errors.As(err, &ze) && ze.status < 500 && ze.status != http.StatusUnauthorized && ze.status != http.StatusForbidden {
		return false, ErrAuthRequest
	}
	return false, classify(err, ErrAuthRequest)
}

type sessionAnswer struct {
	SessionID    string `json:"sessionId"`
	SessionToken string `json:"sessionToken"`
	Challenges   struct {
		WebAuthN struct {
			Options map[string]any `json:"publicKeyCredentialRequestOptions"`
		} `json:"webAuthN"`
	} `json:"challenges"`
}

func challenges(c *Challenge) map[string]any {
	if c == nil {
		return nil
	}
	uv := "USER_VERIFICATION_REQUIREMENT_DISCOURAGED"
	if c.Verify {
		uv = "USER_VERIFICATION_REQUIREMENT_REQUIRED"
	}
	return map[string]any{"webAuthN": map[string]any{"domain": c.Domain, "userVerificationRequirement": uv}}
}

// CreateSession implements Zitadel: POST /v2/sessions with a user check.
func (z *REST) CreateSession(ctx context.Context, loginName string, c *Challenge) (Session, error) {
	body := map[string]any{"checks": map[string]any{"user": map[string]any{"loginName": loginName}}}
	if ch := challenges(c); ch != nil {
		body["challenges"] = ch
	}
	var a sessionAnswer
	if err := z.call(ctx, http.MethodPost, "/v2/sessions", body, &a); err != nil {
		return Session{}, classify(err, ErrUnknownUser)
	}
	return Session{ID: a.SessionID, Token: a.SessionToken, WebAuthn: a.Challenges.WebAuthN.Options}, nil
}

// Check implements Zitadel: PATCH /v2/sessions/{id}.
func (z *REST) Check(ctx context.Context, s Session, f Factor, c *Challenge) (Session, error) {
	checks := map[string]any{}
	wrong := ErrWrongSecret
	switch {
	case f.Password != "":
		checks["password"] = map[string]any{"password": f.Password}
	case f.TOTP != "":
		checks["totp"] = map[string]any{"code": f.TOTP}
		wrong = ErrWrongCode
	case f.WebAuthn != nil:
		checks["webAuthN"] = map[string]any{"credentialAssertionData": f.WebAuthn}
	}
	body := map[string]any{"sessionToken": s.Token}
	if len(checks) > 0 {
		body["checks"] = checks
	}
	if ch := challenges(c); ch != nil {
		body["challenges"] = ch
	}
	var a sessionAnswer
	if err := z.call(ctx, http.MethodPatch, "/v2/sessions/"+url.PathEscape(s.ID), body, &a); err != nil {
		return Session{}, classify(err, wrong)
	}
	return Session{ID: s.ID, Token: a.SessionToken, WebAuthn: a.Challenges.WebAuthN.Options}, nil
}

type verified struct {
	VerifiedAt   time.Time `json:"verifiedAt"`
	UserVerified bool      `json:"userVerified"`
	ID           string    `json:"id"`
}

// Factors implements Zitadel: GET /v2/sessions/{id}.
func (z *REST) Factors(ctx context.Context, s Session) (Factors, error) {
	var a struct {
		Session struct {
			Factors struct {
				User     verified `json:"user"`
				Password verified `json:"password"`
				WebAuthN verified `json:"webAuthN"`
				TOTP     verified `json:"totp"`
				OTPSMS   verified `json:"otpSms"`
				OTPEmail verified `json:"otpEmail"`
				Intent   verified `json:"intent"`
			} `json:"factors"`
		} `json:"session"`
	}
	path := "/v2/sessions/" + url.PathEscape(s.ID) + "?sessionToken=" + url.QueryEscape(s.Token)
	if err := z.call(ctx, http.MethodGet, path, nil, &a); err != nil {
		return Factors{}, classify(err, ErrWrongSecret)
	}
	f := a.Session.Factors
	return Factors{
		UserID: f.User.ID, Password: f.Password.VerifiedAt, TOTP: f.TOTP.VerifiedAt,
		WebAuthn: f.WebAuthN.VerifiedAt, UserVerified: f.WebAuthN.UserVerified,
		OTPEmail: f.OTPEmail.VerifiedAt, OTPSMS: f.OTPSMS.VerifiedAt, Intent: f.Intent.VerifiedAt,
	}, nil
}

// Methods implements Zitadel: GET /v2/users/{id}/authentication_methods.
func (z *REST) Methods(ctx context.Context, userID string) ([]string, error) {
	var a struct {
		Types []string `json:"authMethodTypes"`
	}
	if err := z.call(ctx, http.MethodGet, "/v2/users/"+url.PathEscape(userID)+"/authentication_methods", nil, &a); err != nil {
		return nil, classify(err, ErrUnknownUser)
	}
	return a.Types, nil
}

// Settings implements Zitadel: GET /v2/settings/login.
func (z *REST) Settings(ctx context.Context) (Settings, error) {
	var a struct {
		Settings struct {
			ForceMFA          bool     `json:"forceMfa"`
			ForceMFALocalOnly bool     `json:"forceMfaLocalOnly"`
			PasswordCheck     string   `json:"passwordCheckLifetime"`
			SecondFactorCheck string   `json:"secondFactorCheckLifetime"`
			MultiFactorCheck  string   `json:"multiFactorCheckLifetime"`
			PasskeysType      string   `json:"passkeysType"`
			SecondFactors     []string `json:"secondFactors"`
			AllowRegister     bool     `json:"allowRegister"`
			AllowExternalIDP  bool     `json:"allowExternalIdp"`
			ExternalCheck     string   `json:"externalLoginCheckLifetime"`
		} `json:"settings"`
	}
	if err := z.call(ctx, http.MethodGet, "/v2/settings/login", nil, &a); err != nil {
		return Settings{}, classify(err, ErrUnavailable)
	}
	s := a.Settings
	return Settings{
		ForceMFA: s.ForceMFA, ForceMFALocalOnly: s.ForceMFALocalOnly,
		PasswordCheck: lifetime(s.PasswordCheck), SecondFactorCheck: lifetime(s.SecondFactorCheck),
		MultiFactorCheck: lifetime(s.MultiFactorCheck),
		PasskeysAllowed:  s.PasskeysType == "PASSKEYS_TYPE_ALLOWED",
		TOTPAllowed:      has(s.SecondFactors, "SECOND_FACTOR_TYPE_OTP"),
		U2FAllowed:       has(s.SecondFactors, "SECOND_FACTOR_TYPE_U2F"),
		RegisterAllowed:  s.AllowRegister,
		ProvidersAllowed: s.AllowExternalIDP,
		ProviderCheck:    lifetime(s.ExternalCheck),
	}, nil
}

// lifetime reads a protobuf Duration ("864000s"); missing or unreadable is
// zero, which the policy treats as "never valid".
func lifetime(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0
	}
	return d
}

// Finish implements Zitadel: CreateCallback, POST /v2/oidc/auth_requests/{id}.
func (z *REST) Finish(ctx context.Context, authRequestID string, s Session) (string, error) {
	var a struct {
		CallbackURL string `json:"callbackUrl"`
	}
	body := map[string]any{"session": map[string]any{"sessionId": s.ID, "sessionToken": s.Token}}
	if err := z.call(ctx, http.MethodPost, "/v2/oidc/auth_requests/"+url.PathEscape(authRequestID), body, &a); err != nil {
		return "", classify(err, ErrAuthRequest)
	}
	return a.CallbackURL, nil
}

// AddTOTP implements Zitadel: POST /v2/users/{id}/totp.
func (z *REST) AddTOTP(ctx context.Context, userID string) (string, string, error) {
	var a struct {
		URI    string `json:"uri"`
		Secret string `json:"secret"`
	}
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/totp", map[string]any{}, &a); err != nil {
		return "", "", classify(err, ErrUnavailable)
	}
	return a.URI, a.Secret, nil
}

// VerifyTOTP implements Zitadel: POST /v2/users/{id}/totp/verify.
func (z *REST) VerifyTOTP(ctx context.Context, userID, code string) error {
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/totp/verify", map[string]any{"code": code}, nil); err != nil {
		return classify(err, ErrWrongCode)
	}
	return nil
}

// StartWebAuthn implements Zitadel: POST /v2/users/{id}/passkeys or /u2f.
func (z *REST) StartWebAuthn(ctx context.Context, userID, domain string, passkey bool) (string, map[string]any, error) {
	var a struct {
		PasskeyID string         `json:"passkeyId"`
		U2FID     string         `json:"u2fId"`
		Options   map[string]any `json:"publicKeyCredentialCreationOptions"`
	}
	kind := "/u2f"
	if passkey {
		kind = "/passkeys"
	}
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+kind, map[string]any{"domain": domain}, &a); err != nil {
		return "", nil, classify(err, ErrUnavailable)
	}
	if passkey {
		return a.PasskeyID, a.Options, nil
	}
	return a.U2FID, a.Options, nil
}

// FinishWebAuthn implements Zitadel: POST /v2/users/{id}/passkeys/{passkey_id}
// or /u2f/{u2f_id}.
func (z *REST) FinishWebAuthn(ctx context.Context, userID, id string, passkey bool, credential map[string]any, name string) error {
	path, body := "/u2f/", map[string]any{"publicKeyCredential": credential, "tokenName": name}
	if passkey {
		path, body = "/passkeys/", map[string]any{"publicKeyCredential": credential, "passkeyName": name}
	}
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+path+url.PathEscape(id), body, nil); err != nil {
		return classify(err, ErrWrongSecret)
	}
	return nil
}

// CreateUserSession implements Zitadel: POST /v2/sessions.
func (z *REST) CreateUserSession(ctx context.Context, userID string) (Session, error) {
	var a struct {
		SessionID    string `json:"sessionId"`
		SessionToken string `json:"sessionToken"`
	}
	body := map[string]any{"checks": map[string]any{"user": map[string]any{"userId": userID}}}
	if err := z.call(ctx, http.MethodPost, "/v2/sessions", body, &a); err != nil {
		return Session{}, classify(err, ErrUnknownUser)
	}
	return Session{ID: a.SessionID, Token: a.SessionToken}, nil
}

// ready is the state of a factor that can be used; one whose
// registration was never finished is not.
const ready = "AUTH_FACTOR_STATE_READY"

// Registered implements Zitadel: POST /v2/users/{id}/passkeys/_search and
// /authentication_factors/_search, and links.
func (z *REST) Registered(ctx context.Context, userID string) (Registered, error) {
	var passkeys struct {
		Result []struct{ ID, State, Name string } `json:"result"`
	}
	base := "/v2/users/" + url.PathEscape(userID)
	if err := z.call(ctx, http.MethodPost, base+"/passkeys/_search", map[string]any{}, &passkeys); err != nil {
		return Registered{}, classify(err, ErrUnavailable)
	}
	var factors struct {
		Result []struct {
			State string                     `json:"state"`
			OTP   *struct{}                  `json:"otp"`
			U2F   *struct{ ID, Name string } `json:"u2f"`
		} `json:"result"`
	}
	if err := z.call(ctx, http.MethodPost, base+"/authentication_factors/_search", map[string]any{}, &factors); err != nil {
		return Registered{}, classify(err, ErrUnavailable)
	}
	var out Registered
	for _, p := range passkeys.Result {
		if p.State == ready {
			out.Passkeys = append(out.Passkeys, Key{ID: p.ID, Name: p.Name})
		}
	}
	for _, f := range factors.Result {
		switch {
		case f.State != ready:
		case f.OTP != nil:
			out.App = true
		case f.U2F != nil:
			out.SecurityKeys = append(out.SecurityKeys, Key{ID: f.U2F.ID, Name: f.U2F.Name})
		}
	}
	links, err := z.links(ctx, userID)
	if err != nil {
		return Registered{}, err
	}
	out.Links = links
	return out, nil
}

// RemoveMethod implements Zitadel: DELETE /v2/users/{id}/passkeys/{id},
// /u2f/{id}, /totp or /links/{provider}/{external id}.
func (z *REST) RemoveMethod(ctx context.Context, userID string, method Method, id string) error {
	path := "/v2/users/" + url.PathEscape(userID)
	switch method {
	case MethodPasskey:
		path += "/passkeys/" + url.PathEscape(id)
	case MethodSecurityKey:
		path += "/u2f/" + url.PathEscape(id)
	case MethodApp:
		path += "/totp"
	case MethodProvider:
		providerID, externalID, _ := strings.Cut(id, "/")
		path += "/links/" + url.PathEscape(providerID) + "/" + url.PathEscape(externalID)
	default:
		return ErrInvalid
	}
	if err := z.call(ctx, http.MethodDelete, path, nil, nil); err != nil {
		return classify(err, ErrUnavailable)
	}
	return nil
}

// FindUser implements Zitadel: POST /v2/users with the login name.
func (z *REST) FindUser(ctx context.Context, loginName string) (Found, error) {
	var a struct {
		Result []struct {
			UserID string `json:"userId"`
			State  string `json:"state"`
			Human  *struct {
				Email struct {
					Email      string `json:"email"`
					IsVerified bool   `json:"isVerified"`
				} `json:"email"`
			} `json:"human"`
		} `json:"result"`
	}
	body := map[string]any{"queries": []any{map[string]any{"loginNameQuery": map[string]any{
		"loginName": loginName, "method": "TEXT_QUERY_METHOD_EQUALS_IGNORE_CASE"}}}}
	if err := z.call(ctx, http.MethodPost, "/v2/users", body, &a); err != nil {
		return Found{}, classify(err, ErrUnavailable)
	}
	// Not exactly one person: no telling whose it is.
	if len(a.Result) != 1 || a.Result[0].Human == nil {
		return Found{}, ErrUnknownUser
	}
	u := a.Result[0]
	out := Found{ID: u.UserID, Active: u.State == "USER_STATE_ACTIVE"}
	if u.Human.Email.IsVerified {
		out.Email = u.Human.Email.Email
	}
	return out, nil
}

// PasswordRules implements Zitadel: GET /v2/settings/password/complexity.
func (z *REST) PasswordRules(ctx context.Context) (PasswordRules, error) {
	var a struct {
		Settings struct {
			MinLength string `json:"minLength"`
			Uppercase bool   `json:"requiresUppercase"`
			Lowercase bool   `json:"requiresLowercase"`
			Number    bool   `json:"requiresNumber"`
			Symbol    bool   `json:"requiresSymbol"`
		} `json:"settings"`
	}
	if err := z.call(ctx, http.MethodGet, "/v2/settings/password/complexity", nil, &a); err != nil {
		return PasswordRules{}, classify(err, ErrUnavailable)
	}
	s := a.Settings
	n, err := strconv.Atoi(s.MinLength) // a uint64, which protobuf's JSON quotes
	if err != nil {
		n = 1
	}
	return PasswordRules{MinLength: n, Uppercase: s.Uppercase, Lowercase: s.Lowercase, Number: s.Number, Symbol: s.Symbol}, nil
}

// PasswordResetCode implements Zitadel: POST /v2/users/{id}/password_reset.
func (z *REST) PasswordResetCode(ctx context.Context, userID string) (string, error) {
	var a struct {
		Code string `json:"verificationCode"`
	}
	body := map[string]any{"returnCode": map[string]any{}}
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/password_reset", body, &a); err != nil {
		return "", classify(err, ErrUnavailable)
	}
	if a.Code == "" {
		return "", ErrUnavailable
	}
	return a.Code, nil
}

// ResetPassword implements Zitadel: POST /v2/users/{id}/password. Its
// refusals, seen on v4.21.0: "Password is too short (DOMAIN-HuJf6)",
// "Code is invalid (CODE-woT0xc)", "Code not found (COMMAND-2M9fs)" for
// one already used.
func (z *REST) ResetPassword(ctx context.Context, userID, code, password string) error {
	body := map[string]any{
		"newPassword":      map[string]any{"password": password, "changeRequired": false},
		"verificationCode": code,
	}
	err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/password", body, nil)
	if err == nil {
		return nil
	}
	if passwordRefused(err) {
		return ErrPasswordRules
	}
	return classify(err, ErrWrongCode)
}

// passwordRefused: "Password is too short (DOMAIN-HuJf6)" and the like.
func passwordRefused(err error) bool {
	var ze *zError
	return errors.As(err, &ze) && ze.status == http.StatusBadRequest && strings.HasPrefix(ze.message, "Password ")
}

// CreateUser implements Zitadel: POST /v2/users/human, with the address
// as the login name. A login name that is taken is 409 "User already
// exists (V3-DKcYh)", whatever its case (checked on v4.21.0).
func (z *REST) CreateUser(ctx context.Context, n NewAccount, password string, link *Link) (string, error) {
	body := map[string]any{
		"username": n.Email,
		"profile":  map[string]any{"givenName": n.GivenName, "familyName": n.FamilyName, "preferredLanguage": n.Language},
		"email":    map[string]any{"email": n.Email, "isVerified": true},
	}
	if password != "" {
		body["password"] = map[string]any{"password": password, "changeRequired": false}
	}
	if link != nil {
		body["idpLinks"] = []any{idpLink(*link)}
	}
	var a struct {
		UserID string `json:"userId"`
	}
	err := z.call(ctx, http.MethodPost, "/v2/users/human", body, &a)
	var ze *zError
	switch {
	case err == nil && a.UserID != "":
		z.awaitUser(ctx, a.UserID)
		return a.UserID, nil
	case err == nil:
		return "", ErrUnavailable
	case passwordRefused(err):
		return "", ErrPasswordRules
	case errors.As(err, &ze) && ze.status == http.StatusConflict:
		return "", ErrUserExists
	}
	return "", classify(err, ErrUnavailable)
}

// awaitUser waits, for a few seconds at most, until Zitadel can find a user
// it just created: what it reads from lags what it writes, and a session
// started meanwhile says there is no such user (seen on v4.21.0). Giving
// up is no error: the account is made, and the next call says what is
// wrong.
func (z *REST) awaitUser(ctx context.Context, userID string) {
	for range 20 {
		err := z.call(ctx, http.MethodGet, "/v2/users/"+url.PathEscape(userID), nil, nil)
		var ze *zError
		if !errors.As(err, &ze) || ze.status != http.StatusNotFound {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Providers implements Zitadel: GET /v2/settings/login/idps. Zitadel has
// no Facebook of its own, so it is the generic OAuth one named Facebook.
func (z *REST) Providers(ctx context.Context) ([]Provider, error) {
	var a struct {
		Providers []struct{ ID, Name, Type string } `json:"identityProviders"`
	}
	if err := z.call(ctx, http.MethodGet, "/v2/settings/login/idps", nil, &a); err != nil {
		return nil, classify(err, ErrUnavailable)
	}
	byKind := map[ProviderKind]string{}
	for _, p := range a.Providers {
		var kind ProviderKind
		switch {
		case p.Type == "IDENTITY_PROVIDER_TYPE_GOOGLE":
			kind = Google
		case p.Type == "IDENTITY_PROVIDER_TYPE_AZURE_AD":
			kind = Microsoft
		case p.Type == "IDENTITY_PROVIDER_TYPE_OAUTH" && p.Name == "Facebook":
			kind = Facebook
		default:
			continue
		}
		if byKind[kind] == "" {
			byKind[kind] = p.ID
		}
	}
	var out []Provider
	for _, kind := range []ProviderKind{Google, Microsoft, Facebook} {
		if id := byKind[kind]; id != "" {
			out = append(out, Provider{ID: id, Kind: kind})
		}
	}
	return out, nil
}

// StartIntent implements Zitadel: POST /v2/idp_intents.
func (z *REST) StartIntent(ctx context.Context, providerID, success, failure string) (string, error) {
	var a struct {
		AuthURL string `json:"authUrl"`
	}
	body := map[string]any{"idpId": providerID, "urls": map[string]any{"successUrl": success, "failureUrl": failure}}
	if err := z.call(ctx, http.MethodPost, "/v2/idp_intents", body, &a); err != nil {
		return "", classify(err, ErrUnavailable)
	}
	if a.AuthURL == "" {
		return "", ErrUnavailable
	}
	return a.AuthURL, nil
}

// rawProfile is where the providers put a name and an address in what
// they answer. Zitadel fills in addHumanUser for those it knows, and not
// for a generic OAuth one (seen on v4.21.0).
type rawProfile struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// ReadIntent implements Zitadel: POST /v2/idp_intents/{id}. The answer
// also holds the provider's own token, which is not kept.
func (z *REST) ReadIntent(ctx context.Context, in Intent) (Identity, error) {
	var a struct {
		UserID      string `json:"userId"`
		Information struct {
			ProviderID string `json:"idpId"`
			ExternalID string `json:"userId"`
			UserName   string `json:"userName"`
			Raw        struct {
				RawInfo rawProfile `json:"RawInfo"`
			} `json:"rawInformation"`
		} `json:"idpInformation"`
		New struct {
			Profile struct {
				GivenName  string `json:"givenName"`
				FamilyName string `json:"familyName"`
			} `json:"profile"`
			Email struct {
				Email      string `json:"email"`
				IsVerified bool   `json:"isVerified"`
			} `json:"email"`
		} `json:"addHumanUser"`
	}
	if err := z.call(ctx, http.MethodPost, "/v2/idp_intents/"+url.PathEscape(in.ID), map[string]any{"idpIntentToken": in.Token}, &a); err != nil {
		return Identity{}, classify(err, ErrAuthRequest)
	}
	raw := a.Information.Raw.RawInfo
	out := Identity{
		ProviderID: a.Information.ProviderID, ExternalID: a.Information.ExternalID, UserName: a.Information.UserName, UserID: a.UserID,
		Email: a.New.Email.Email, EmailVerified: a.New.Email.Email != "" && a.New.Email.IsVerified,
		GivenName: a.New.Profile.GivenName, FamilyName: a.New.Profile.FamilyName,
	}
	out.Email = first(out.Email, raw.Email)
	out.GivenName, out.FamilyName = first(out.GivenName, raw.FirstName), first(out.FamilyName, raw.LastName)
	return out, nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// CreateIntentSession implements Zitadel: POST /v2/sessions. An intent
// used before is 400 "Intent has not succeeded (COMMAND-Df4bw)".
func (z *REST) CreateIntentSession(ctx context.Context, userID string, in Intent) (Session, error) {
	body := map[string]any{"checks": map[string]any{
		"user":      map[string]any{"userId": userID},
		"idpIntent": map[string]any{"idpIntentId": in.ID, "idpIntentToken": in.Token},
	}}
	var a sessionAnswer
	if err := z.call(ctx, http.MethodPost, "/v2/sessions", body, &a); err != nil {
		return Session{}, classify(err, ErrAuthRequest)
	}
	return Session{ID: a.SessionID, Token: a.SessionToken}, nil
}

func idpLink(l Link) map[string]any {
	return map[string]any{"idpId": l.ProviderID, "userId": l.ExternalID, "userName": l.UserName}
}

// AddLink implements Zitadel: POST /v2/users/{id}/links.
func (z *REST) AddLink(ctx context.Context, userID string, l Link) error {
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/links", map[string]any{"idpLink": idpLink(l)}, nil); err != nil {
		return classify(err, ErrAuthRequest)
	}
	return nil
}

// links lists the providers' accounts connected to a user: POST
// /v2/users/{id}/links/_search.
func (z *REST) links(ctx context.Context, userID string) ([]Link, error) {
	var a struct {
		Result []struct {
			ProviderID string `json:"idpId"`
			ExternalID string `json:"userId"`
			UserName   string `json:"userName"`
		} `json:"result"`
	}
	if err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/links/_search", map[string]any{}, &a); err != nil {
		return nil, classify(err, ErrUnavailable)
	}
	if len(a.Result) == 0 {
		return nil, nil
	}
	providers, err := z.Providers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Link, len(a.Result))
	for i, l := range a.Result {
		out[i] = Link{ProviderID: l.ProviderID, ExternalID: l.ExternalID, UserName: l.UserName}
		for _, p := range providers {
			if p.ID == l.ProviderID {
				out[i].Kind = p.Kind
			}
		}
	}
	return out, nil
}

// Profile implements Zitadel: GET /v2/users/{id}.
func (z *REST) Profile(ctx context.Context, userID string) (UserProfile, error) {
	var a struct {
		User struct {
			Username string `json:"username"`
			Human    *struct {
				Profile struct {
					GivenName  string `json:"givenName"`
					FamilyName string `json:"familyName"`
				} `json:"profile"`
				Email struct {
					Email      string `json:"email"`
					IsVerified bool   `json:"isVerified"`
				} `json:"email"`
			} `json:"human"`
		} `json:"user"`
	}
	if err := z.call(ctx, http.MethodGet, "/v2/users/"+url.PathEscape(userID), nil, &a); err != nil {
		return UserProfile{}, classify(err, ErrUnavailable)
	}
	h := a.User.Human
	if h == nil {
		return UserProfile{}, ErrUnknownUser
	}
	out := UserProfile{GivenName: h.Profile.GivenName, FamilyName: h.Profile.FamilyName, Username: a.User.Username}
	if h.Email.IsVerified {
		out.Email = h.Email.Email
	}
	return out, nil
}

// UpdateUser implements Zitadel: PUT /v2/users/human/{id}, which the login
// client may call (checked on v4.21.0). The display name follows the two
// names, as Zitadel's own console sets it.
func (z *REST) UpdateUser(ctx context.Context, userID string, u UserUpdate) error {
	body := map[string]any{}
	if u.GivenName != "" || u.FamilyName != "" {
		body["profile"] = map[string]any{"givenName": u.GivenName, "familyName": u.FamilyName,
			"displayName": strings.TrimSpace(u.GivenName + " " + u.FamilyName)}
	}
	if u.Email != "" {
		body["email"] = map[string]any{"email": u.Email, "isVerified": true}
	}
	if u.Username != "" {
		body["username"] = u.Username
	}
	if len(body) == 0 {
		return nil
	}
	err := z.call(ctx, http.MethodPut, "/v2/users/human/"+url.PathEscape(userID), body, nil)
	var ze *zError
	if errors.As(err, &ze) && ze.status == http.StatusConflict {
		return ErrUserExists
	}
	return classify(err, ErrInvalid)
}

// DeactivateUser implements Zitadel: POST /v2/users/{id}/deactivate.
// Zitadel answers a user already inactive with 400 "User already
// inactive (COMMAND-5gunjw0cd7)" (seen on v4.21.0), which is what was
// wanted.
func (z *REST) DeactivateUser(ctx context.Context, userID string) error {
	err := z.call(ctx, http.MethodPost, "/v2/users/"+url.PathEscape(userID)+"/deactivate", map[string]any{}, nil)
	var ze *zError
	if errors.As(err, &ze) && strings.Contains(ze.message, "COMMAND-5gunjw0cd7") {
		return nil
	}
	return classify(err, ErrInvalid)
}
