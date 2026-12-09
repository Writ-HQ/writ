package webhooks

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// SecretPrefix starts every signing secret, as Standard Webhooks does.
const SecretPrefix = "whsec_"

// secretBytes is the length of a secret's random part.
const secretBytes = 32

// KeySize is WEBHOOK_SECRET_KEY's length in bytes (AES-256).
const KeySize = 32

const sealVersion byte = 1

var errCannotOpen = errors.New("webhooks: a secret could not be opened (has WEBHOOK_SECRET_KEY changed?)")

// NewSecret returns a new signing secret: SecretPrefix and 32 random
// bytes in base64.
func NewSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return SecretPrefix + base64.StdEncoding.EncodeToString(b), nil
}

// Sign returns the webhook-signature header for one attempt: "v1," and
// the base64 HMAC-SHA256, under the secret's bytes, of
// "{id}.{timestamp}.{body}".
func Sign(secret, id string, timestamp int64, body []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, SecretPrefix))
	if err != nil || !strings.HasPrefix(secret, SecretPrefix) {
		return "", errors.New("webhooks: a secret is not whsec_ and base64")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + strconv.FormatInt(timestamp, 10) + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Sealer seals and opens endpoints' secrets with AES-GCM, each bound to
// its tenant and endpoint, so that the database alone cannot sign and a
// secret copied to another row does not open. The key is
// WEBHOOK_SECRET_KEY, which the API (adding endpoints) and the worker
// (signing) both need.
type Sealer struct {
	aead cipher.AEAD
}

// NewSealer returns a Sealer with key, which must be KeySize bytes.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("webhooks: the secret key must be %d bytes", KeySize)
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

// SealerFromBase64 returns a Sealer from WEBHOOK_SECRET_KEY's value, or nil
// for an empty one.
func SealerFromBase64(key string) (*Sealer, error) {
	if key == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != KeySize {
		return nil, errors.New("WEBHOOK_SECRET_KEY: must be 32 bytes in base64 (openssl rand -base64 32)")
	}
	return NewSealer(raw)
}

func secretAAD(tenantID, endpointID uuid.UUID) []byte {
	return []byte("writ/webhook-secret/v1/" + tenantID.String() + "/" + endpointID.String())
}

// Seal returns secret sealed for one endpoint.
func (s *Sealer) Seal(secret string, tenantID, endpointID uuid.UUID) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{sealVersion}, nonce...)
	return s.aead.Seal(out, nonce, []byte(secret), secretAAD(tenantID, endpointID)), nil
}

// Open returns the secret sealed for one endpoint.
func (s *Sealer) Open(sealed []byte, tenantID, endpointID uuid.UUID) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < 1+n || sealed[0] != sealVersion {
		return "", errCannotOpen
	}
	plain, err := s.aead.Open(nil, sealed[1:1+n], sealed[1+n:], secretAAD(tenantID, endpointID))
	if err != nil {
		return "", errCannotOpen
	}
	return string(plain), nil
}
