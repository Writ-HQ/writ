package signin

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// fakeUser is an account in the fake Zitadel. Fictional data only.
type fakeUser struct {
	id       string
	password string
	totp     string
	methods  []string
	locked   bool
	// lockedAtStart: Zitadel refuses even the user check.
	lockedAtStart bool
	// verifies: the passkey verifies the user.
	verifies bool
	// pendingTOTP: an app added and not yet verified, with this code.
	pendingTOTP string
	// pending: WebAuthn registrations started, by id: passkey or not.
	pending map[string]bool
	names   []string
	// keys: the passkeys and security keys, as Registered lists them.
	passkeys, securityKeys []Key
	removed                []string
	// unverified: Zitadel has not verified its address.
	unverified bool
	// resetCode: the latest code that can set the password.
	resetCode string
	links     []Link
	// given and family are the names; email is the address when it is not
	// the login name.
	given, family, email string
	// updates: what UpdateUser was asked.
	updates []UserUpdate
}

type fakeSession struct {
	user    *fakeUser
	token   string
	factors Factors
}

// fakeZitadel keeps users and sessions in memory and records calls.
type fakeZitadel struct {
	mu         sync.Mutex
	now        func() time.Time
	users      map[string]*fakeUser
	sessions   map[string]*fakeSession
	settings   Settings
	requests   map[string]bool
	callback   string
	challenges []Challenge
	finished   int
	n          int
	down       bool
	// create: the auth request asks for a new account.
	create  bool
	created []NewAccount
	// intents: what providers answered, by id. The token is "tok-" and the
	// id.
	intents map[string]*fakeIntent
	// success and failure are where the last intent comes back to.
	success, failure string
}

type fakeIntent struct {
	who  Identity
	used bool
}

func newFake(now func() time.Time) *fakeZitadel {
	return &fakeZitadel{
		now:      now,
		users:    map[string]*fakeUser{},
		sessions: map[string]*fakeSession{},
		requests: map[string]bool{"ar-1": true},
		callback: "https://app.example.org/api/auth/callback?code=c-1&state=s-1",
		settings: Settings{ForceMFA: true, PasswordCheck: 240 * time.Hour, SecondFactorCheck: 18 * time.Hour, MultiFactorCheck: 12 * time.Hour,
			ProviderCheck: 240 * time.Hour, ProvidersAllowed: true, PasskeysAllowed: true, TOTPAllowed: true, U2FAllowed: true},
		intents: map[string]*fakeIntent{},
	}
}

func (f *fakeZitadel) AuthRequest(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return false, ErrUnavailable
	}
	if !f.requests[id] {
		return false, ErrAuthRequest
	}
	return f.create, nil
}

func (f *fakeZitadel) newToken(s *fakeSession) string {
	f.n++
	s.token = fmt.Sprintf("tok-%d", f.n)
	return s.token
}

func (f *fakeZitadel) challenge(c *Challenge) map[string]any {
	if c == nil {
		return nil
	}
	f.challenges = append(f.challenges, *c)
	// As the local Zitadel gave it (v4.21.0, 2026-12-16).
	return map[string]any{"publicKey": map[string]any{"challenge": "Y2hhbGxlbmdl", "rpId": c.Domain, "timeout": float64(300000),
		"userVerification": "required", "allowCredentials": []any{map[string]any{"id": "Y3JlZC0x", "type": "public-key"}}}}
}

func (f *fakeZitadel) CreateSession(_ context.Context, login string, c *Challenge) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[login]
	if !ok {
		return Session{}, ErrUnknownUser
	}
	if u.lockedAtStart {
		return Session{}, ErrLocked
	}
	f.n++
	id := fmt.Sprintf("ses-%d", f.n)
	s := &fakeSession{user: u, factors: Factors{UserID: u.id}}
	f.sessions[id] = s
	return Session{ID: id, Token: f.newToken(s), WebAuthn: f.challenge(c)}, nil
}

func (f *fakeZitadel) session(s Session) (*fakeSession, error) {
	got, ok := f.sessions[s.ID]
	if !ok || got.token != s.Token {
		return nil, ErrUnknownUser
	}
	return got, nil
}

func (f *fakeZitadel) Check(_ context.Context, s Session, check Factor, c *Challenge) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	got, err := f.session(s)
	if err != nil {
		return Session{}, err
	}
	u := got.user
	now := f.now()
	switch {
	case check.Password != "":
		if u.locked {
			return Session{}, ErrLocked
		}
		if check.Password != u.password {
			return Session{}, ErrWrongSecret
		}
		got.factors.Password = now
	case check.TOTP != "":
		if check.TOTP != u.totp {
			return Session{}, ErrWrongCode
		}
		got.factors.TOTP = now
	case check.WebAuthn != nil:
		if check.WebAuthn["id"] != "cred-1" {
			return Session{}, ErrWrongSecret
		}
		got.factors.WebAuthn, got.factors.UserVerified = now, u.verifies
	}
	return Session{ID: s.ID, Token: f.newToken(got), WebAuthn: f.challenge(c)}, nil
}

func (f *fakeZitadel) Factors(_ context.Context, s Session) (Factors, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	got, err := f.session(s)
	if err != nil {
		return Factors{}, err
	}
	return got.factors, nil
}

func (f *fakeZitadel) Methods(_ context.Context, userID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.id == userID {
			return u.methods, nil
		}
	}
	return nil, ErrUnknownUser
}

func (f *fakeZitadel) Settings(context.Context) (Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings, nil
}

func (f *fakeZitadel) Finish(_ context.Context, authRequestID string, s Session) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.session(s); err != nil {
		return "", err
	}
	if !f.requests[authRequestID] {
		return "", ErrAuthRequest
	}
	delete(f.requests, authRequestID)
	f.finished++
	return f.callback, nil
}

func (f *fakeZitadel) user(id string) *fakeUser {
	for _, u := range f.users {
		if u.id == id {
			return u
		}
	}
	return nil
}

func (f *fakeZitadel) AddTOTP(_ context.Context, userID string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	if u == nil {
		return "", "", ErrUnknownUser
	}
	u.pendingTOTP = "246810"
	return "otpauth://totp/Writ:" + userID + "?secret=FICTIONAL", "FICTIONAL", nil
}

func (f *fakeZitadel) VerifyTOTP(_ context.Context, userID, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	if u == nil || u.pendingTOTP == "" || code != u.pendingTOTP {
		return ErrWrongCode
	}
	u.totp, u.pendingTOTP = code, ""
	u.methods = append(u.methods, methodTOTP)
	return nil
}

func (f *fakeZitadel) StartWebAuthn(_ context.Context, userID, domain string, passkey bool) (string, map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	if u == nil {
		return "", nil, ErrUnknownUser
	}
	if u.pending == nil {
		u.pending = map[string]bool{}
	}
	f.n++
	id := fmt.Sprintf("reg-%d", f.n)
	u.pending[id] = passkey
	return id, map[string]any{"publicKey": map[string]any{"rp": map[string]any{"id": domain}}}, nil
}

func (f *fakeZitadel) FinishWebAuthn(_ context.Context, userID, id string, passkey bool, credential map[string]any, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	if u == nil {
		return ErrUnknownUser
	}
	was, ok := u.pending[id]
	if !ok || was != passkey || credential["id"] != "cred-1" {
		return ErrWrongSecret
	}
	delete(u.pending, id)
	u.names = append(u.names, name)
	if passkey {
		u.methods, u.verifies = append(u.methods, methodPasskey), true
	} else {
		u.methods = append(u.methods, methodU2F)
	}
	return nil
}

func (f *fakeZitadel) CreateUserSession(ctx context.Context, userID string) (Session, error) {
	for login, u := range f.users {
		if u.id == userID {
			return f.CreateSession(ctx, login, nil)
		}
	}
	return Session{}, ErrUnknownUser
}

func (f *fakeZitadel) Registered(_ context.Context, userID string) (Registered, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return Registered{}, ErrUnavailable
	}
	u := f.user(userID)
	if u == nil {
		return Registered{}, ErrUnknownUser
	}
	return Registered{Passkeys: u.passkeys, SecurityKeys: u.securityKeys, App: has(u.methods, methodTOTP), Links: u.links}, nil
}

func (f *fakeZitadel) RemoveMethod(_ context.Context, userID string, method Method, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	u.removed = append(u.removed, string(method)+":"+id)
	return nil
}

func (f *fakeZitadel) FindUser(_ context.Context, login string) (Found, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return Found{}, ErrUnavailable
	}
	u, ok := f.users[login]
	if !ok {
		return Found{}, ErrUnknownUser
	}
	out := Found{ID: u.id, Active: !u.locked}
	if !u.unverified {
		out.Email = login
	}
	return out, nil
}

func (f *fakeZitadel) PasswordRules(context.Context) (PasswordRules, error) {
	return PasswordRules{MinLength: 8, Uppercase: true, Lowercase: true, Number: true, Symbol: true}, nil
}

func (f *fakeZitadel) PasswordResetCode(_ context.Context, userID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	u := f.user(userID)
	u.resetCode = fmt.Sprintf("CODE%d", f.n)
	return u.resetCode, nil
}

func (f *fakeZitadel) ResetPassword(_ context.Context, userID, code, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.user(userID)
	if u.resetCode == "" || code != u.resetCode {
		return ErrWrongCode
	}
	if len(password) < 8 {
		return ErrPasswordRules
	}
	u.password, u.resetCode = password, ""
	return nil
}

func (f *fakeZitadel) CreateUser(_ context.Context, n NewAccount, password string, link *Link) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.users[n.Email]; ok {
		return "", ErrUserExists
	}
	if link == nil && len(password) < 8 {
		return "", ErrPasswordRules
	}
	f.n++
	id := fmt.Sprintf("new-%d", f.n)
	u := &fakeUser{id: id, password: password, methods: []string{methodPassword}}
	if link != nil {
		u.methods, u.links = []string{methodProvider}, []Link{*link}
	}
	f.users[n.Email] = u
	f.created = append(f.created, n)
	return id, nil
}

func (f *fakeZitadel) Providers(context.Context) ([]Provider, error) {
	return []Provider{{ID: "idp-g", Kind: Google}, {ID: "idp-f", Kind: Facebook}}, nil
}

func (f *fakeZitadel) StartIntent(_ context.Context, providerID, success, failure string) (string, error) {
	f.success, f.failure = success, failure
	return "https://provider.example.org/" + providerID, nil
}

func (f *fakeZitadel) intent(in Intent) (*fakeIntent, error) {
	got := f.intents[in.ID]
	if got == nil || in.Token != "tok-"+in.ID {
		return nil, ErrAuthRequest
	}
	return got, nil
}

func (f *fakeZitadel) ReadIntent(_ context.Context, in Intent) (Identity, error) {
	got, err := f.intent(in)
	if err != nil || got.used {
		return Identity{}, ErrAuthRequest
	}
	who := got.who
	for _, u := range f.users {
		for _, l := range u.links {
			if l.ProviderID == who.ProviderID && l.ExternalID == who.ExternalID {
				who.UserID = u.id
			}
		}
	}
	return who, nil
}

func (f *fakeZitadel) CreateIntentSession(ctx context.Context, userID string, in Intent) (Session, error) {
	who, err := f.ReadIntent(ctx, in)
	if err != nil || who.UserID != userID {
		return Session{}, ErrAuthRequest
	}
	f.intents[in.ID].used = true
	s, err := f.CreateUserSession(ctx, userID)
	if err == nil {
		f.sessions[s.ID].factors.Intent = f.now()
	}
	return s, err
}

func (f *fakeZitadel) AddLink(_ context.Context, userID string, l Link) error {
	u := f.user(userID)
	u.links, u.methods = append(u.links, l), append(u.methods, methodProvider)
	return nil
}

func (f *fakeZitadel) login(u *fakeUser) string {
	for k, v := range f.users {
		if v == u {
			return k
		}
	}
	return ""
}

func (f *fakeZitadel) Profile(_ context.Context, userID string) (UserProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return UserProfile{}, ErrUnavailable
	}
	u := f.user(userID)
	if u == nil {
		return UserProfile{}, ErrUnknownUser
	}
	login := f.login(u)
	out := UserProfile{GivenName: u.given, FamilyName: u.family, Username: login, Email: u.email}
	if out.Email == "" && !u.unverified {
		out.Email = login
	}
	return out, nil
}

func (f *fakeZitadel) UpdateUser(_ context.Context, userID string, up UserUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrUnavailable
	}
	u := f.user(userID)
	if u == nil {
		return ErrUnknownUser
	}
	if up.Username != "" {
		if other, ok := f.users[up.Username]; ok && other != u {
			return ErrUserExists
		}
		delete(f.users, f.login(u))
		f.users[up.Username] = u
	}
	if up.GivenName != "" {
		u.given, u.family = up.GivenName, up.FamilyName
	}
	if up.Email != "" {
		u.email, u.unverified = up.Email, false
	}
	u.updates = append(u.updates, up)
	return nil
}

func (f *fakeZitadel) DeactivateUser(_ context.Context, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return ErrUnavailable
	}
	u := f.user(userID)
	if u == nil {
		return ErrUnknownUser
	}
	u.locked = true
	return nil
}
