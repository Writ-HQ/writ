package signin

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Lifetime is how long a sign-in may take from the email address to the
// last step.
const Lifetime = 10 * time.Minute

// step is what a state lets the visitor do next.
type step string

const (
	// stepFirst: a password, or a passkey when one was offered.
	stepFirst step = "first"
	// stepCode: an authenticator app code, after the password.
	stepCode step = "code"
	// stepKey: a security key or a passkey, after the password.
	stepKey step = "key"
	// stepSetup: the account has a password and no second step, and may
	// start adding one.
	stepSetup step = "setup"
	// stepSetupStarted: one is being added (SetupMethod, SetupID).
	stepSetupStarted step = "setup-started"

	// The steps of changing sign-in methods in Settings (account.go). A
	// sign-in accepts none of them, nor they a sign-in's.

	// stepConfirm: a passkey or a password, to confirm who it is.
	stepConfirm step = "confirm"
	// stepConfirmCode: an authenticator app code, after the password.
	stepConfirmCode step = "confirm-code"
	// stepConfirmKey: a security key, after the password.
	stepConfirmKey step = "confirm-key"
	// stepConfirmed: methods may be changed until the state expires.
	stepConfirmed step = "confirmed"
	// stepReset: a link to choose a new password (reset.go): not a step
	// of a sign-in, and never in a cookie.
	stepReset step = "reset"
	// stepSignUp: creating an account (signup.go), and the emailed code
	// is next.
	stepSignUp step = "sign-up"
	// stepSignUpPassword: the code was right; a password is next.
	stepSignUpPassword step = "sign-up-password"
	// stepProvider: the visitor is at Google, Microsoft or Facebook
	// (provider.go).
	stepProvider step = "provider"
	// stepUnlinked: they came back with an identity linked to no account.
	stepUnlinked step = "unlinked"
	// stepProviderSignUp: an account for that identity is being created,
	// and the emailed code is next.
	stepProviderSignUp step = "provider-sign-up"
	// stepAdding: confirmed, and one is being added (SetupMethod, SetupID).
	stepAdding step = "adding"
	// stepEmail: confirmed, and a code was emailed to a new address
	// (profile.go; SignUp names it).
	stepEmail step = "email"
)

// state is where a sign-in has got to. The web app keeps it, sealed, in an
// httpOnly cookie and sends it back with each step. It holds Zitadel's
// ids and the session token, never the email address: the login name
// appears only as a hash, for the per-login limit.
type state struct {
	AuthRequest string `json:"a"`
	SessionID   string `json:"s,omitempty"`
	Token       string `json:"t,omitempty"`
	UserID      string `json:"u,omitempty"`
	Login       string `json:"l"`
	Unknown     bool   `json:"x,omitempty"`
	Locked      bool   `json:"k,omitempty"`
	// Decoy: the account has no passkey; its challenge was a decoy.
	Decoy       bool   `json:"q,omitempty"`
	Step        step   `json:"p"`
	SetupMethod string `json:"m,omitempty"`
	SetupID     string `json:"i,omitempty"`
	// SignUp is the id of an account being created (signup.go).
	SignUp string `json:"g,omitempty"`
	// Invitation is the token of the invitation it is created for. Secret.
	Invitation string `json:"v,omitempty"`
	// Provider and Kind are the identity provider's; Attempt is in the
	// link it sends the visitor back to; IntentID and IntentToken are what
	// it answered (provider.go). The token is secret.
	Provider    string `json:"o,omitempty"`
	Kind        string `json:"d,omitempty"`
	Attempt     string `json:"n,omitempty"`
	IntentID    string `json:"y,omitempty"`
	IntentToken string `json:"z,omitempty"`
	// Connect: link that identity once the sign-in is complete.
	Connect bool `json:"b,omitempty"`
	// Code is Zitadel's code, in a link to choose a new password. Secret.
	Code    string    `json:"c,omitempty"`
	Expires time.Time `json:"e"`
}

// loginKey is what is kept of a login name: enough to count tries for it,
// nothing to read it back from.
func loginKey(loginName string) string {
	sum := sha256.Sum256([]byte("writ/sign-in/login/" + strings.ToLower(strings.TrimSpace(loginName))))
	return hex.EncodeToString(sum[:16])
}

// errState: the state is not one this server sealed, or it has expired.
var errState = errors.New("signin: state expired or not Writ's")

// sealer seals and opens states with AES-GCM under SIGNIN_STATE_KEY.
type sealer struct {
	aead cipher.AEAD
}

const stateVersion byte = 1

var (
	stateAAD = []byte("writ/sign-in-state/v1")
	linkAAD  = []byte("writ/sign-in-link/v1")
)

// ParseStateKey reads SIGNIN_STATE_KEY, 32 bytes in base64; nil for "".
func ParseStateKey(v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(key) != 32 {
		return nil, errors.New("SIGNIN_STATE_KEY: must be 32 bytes in base64 (openssl rand -base64 32)")
	}
	return key, nil
}

func newSealer(key []byte) (*sealer, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("signin: the state key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead}, nil
}

func (s *sealer) seal(st state) (string, error) {
	plain, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	return s.sealBytes(plain, stateAAD)
}

// sealLink seals a link's token for a job's arguments; it is not a state.
func (s *sealer) sealLink(token string) (string, error) { return s.sealBytes([]byte(token), linkAAD) }

func (s *sealer) openLink(sealed string) (string, error) {
	plain, err := s.openBytes(sealed, linkAAD)
	return string(plain), err
}

func (s *sealer) sealBytes(plain, aad []byte) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := append([]byte{stateVersion}, nonce...)
	out = s.aead.Seal(out, nonce, plain, aad)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

func (s *sealer) openBytes(sealed string, aad []byte) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	n := s.aead.NonceSize()
	if err != nil || len(raw) < 1+n || raw[0] != stateVersion {
		return nil, errState
	}
	plain, err := s.aead.Open(nil, raw[1:1+n], raw[1+n:], aad)
	if err != nil {
		return nil, errState
	}
	return plain, nil
}

func (s *sealer) open(sealed string, now time.Time) (state, error) {
	plain, err := s.openBytes(sealed, stateAAD)
	if err != nil {
		return state{}, err
	}
	var st state
	if err := json.Unmarshal(plain, &st); err != nil || !now.Before(st.Expires) {
		return state{}, errState
	}
	return st, nil
}
