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
	// stepAdding: confirmed, and one is being added (SetupMethod, SetupID).
	stepAdding step = "adding"
)

// state is where a sign-in has got to. The web app keeps it, sealed, in an
// httpOnly cookie and sends it back with each step. It holds Zitadel's
// ids and the session token, never the email address: the login name
// appears only as a hash, for the per-login limit.
type state struct {
	AuthRequest string    `json:"a"`
	SessionID   string    `json:"s,omitempty"`
	Token       string    `json:"t,omitempty"`
	UserID      string    `json:"u,omitempty"`
	Login       string    `json:"l"`
	Unknown     bool      `json:"x,omitempty"`
	Locked      bool      `json:"k,omitempty"`
	Step        step      `json:"p"`
	SetupMethod string    `json:"m,omitempty"`
	SetupID     string    `json:"i,omitempty"`
	Expires     time.Time `json:"e"`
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

var stateAAD = []byte("writ/sign-in-state/v1")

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
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := append([]byte{stateVersion}, nonce...)
	out = s.aead.Seal(out, nonce, plain, stateAAD)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

func (s *sealer) open(sealed string, now time.Time) (state, error) {
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	n := s.aead.NonceSize()
	if err != nil || len(raw) < 1+n || raw[0] != stateVersion {
		return state{}, errState
	}
	plain, err := s.aead.Open(nil, raw[1:1+n], raw[1+n:], stateAAD)
	if err != nil {
		return state{}, errState
	}
	var st state
	if err := json.Unmarshal(plain, &st); err != nil || !now.Before(st.Expires) {
		return state{}, errState
	}
	return st, nil
}
