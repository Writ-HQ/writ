package mailboxes

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// KeySize is MAILBOX_SECRET_KEY's length in bytes (AES-256).
const KeySize = 32

const sealVersion byte = 1

var errCannotOpen = errors.New("mailboxes: a password could not be opened (has MAILBOX_SECRET_KEY changed?)")

// Sealer seals and opens mailboxes' passwords with AES-GCM, each bound to
// its tenant and mailbox, so that the database alone cannot sign in and a
// password copied to another row does not open. Writ has to sign in with
// the password, so it cannot keep a hash. The key is MAILBOX_SECRET_KEY,
// which the API (testing and saving) and the worker (sending) both need.
type Sealer struct {
	aead cipher.AEAD
}

// NewSealer returns a Sealer with key, which must be KeySize bytes.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("mailboxes: the key must be %d bytes", KeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// SealerFromBase64 returns a Sealer from MAILBOX_SECRET_KEY's value, or
// nil for an empty one.
func SealerFromBase64(key string) (*Sealer, error) {
	if key == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != KeySize {
		return nil, errors.New("MAILBOX_SECRET_KEY: must be 32 bytes in base64 (openssl rand -base64 32)")
	}
	return NewSealer(raw)
}

func passwordAAD(tenantID, mailboxID uuid.UUID) []byte {
	return []byte("writ/mailbox-password/v1/" + tenantID.String() + "/" + mailboxID.String())
}

// Seal returns password sealed for one mailbox.
func (s *Sealer) Seal(password string, tenantID, mailboxID uuid.UUID) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{sealVersion}, nonce...)
	return s.aead.Seal(out, nonce, []byte(password), passwordAAD(tenantID, mailboxID)), nil
}

// Open returns the password sealed for one mailbox.
func (s *Sealer) Open(sealed []byte, tenantID, mailboxID uuid.UUID) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < 1+n || sealed[0] != sealVersion {
		return "", errCannotOpen
	}
	plain, err := s.aead.Open(nil, sealed[1:1+n], sealed[1+n:], passwordAAD(tenantID, mailboxID))
	if err != nil {
		return "", errCannotOpen
	}
	return string(plain), nil
}
