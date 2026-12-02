package social

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Sealer seals and opens the Pages' access tokens with AES-GCM, so that
// the database alone is not enough to act as a Page. The key comes from
// SOCIAL_TOKEN_KEY, which the API (connecting) and the worker (sending)
// both need.
//
// Each sealed token is bound to its tenant, platform and Meta id, so a
// token copied from one row to another does not open.
type Sealer struct {
	aead cipher.AEAD
}

// KeySize is the key's length in bytes (AES-256).
const KeySize = 32

// sealVersion is the first byte of a sealed token, for changing the scheme
// or the key later.
const sealVersion byte = 1

// NewSealer returns a Sealer with key, which must be KeySize bytes.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("social: the token key must be %d bytes", KeySize)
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

// Setup returns the stand-in for Meta and the Sealer, from SOCIAL_DIR and
// SOCIAL_TOKEN_KEY (32 bytes in base64). With dir empty, Meta is off and
// both are nil.
func Setup(dir, key string) (Meta, *Sealer, error) {
	if dir == "" {
		return nil, nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != KeySize {
		return nil, nil, errors.New("SOCIAL_TOKEN_KEY: must be 32 bytes in base64 (openssl rand -base64 32), with SOCIAL_DIR")
	}
	sealer, err := NewSealer(raw)
	if err != nil {
		return nil, nil, err
	}
	return StandIn{Dir: dir}, sealer, nil
}

var errCannotOpen = errors.New("social: an access token could not be opened (has SOCIAL_TOKEN_KEY changed?)")

func tokenAAD(tenantID uuid.UUID, platform Platform, externalID string) []byte {
	return []byte("writ/social-token/v1/" + tenantID.String() + "/" + string(platform) + "/" + externalID)
}

// Seal returns token sealed for one account.
func (s *Sealer) Seal(token string, tenantID uuid.UUID, platform Platform, externalID string) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{sealVersion}, nonce...)
	return s.aead.Seal(out, nonce, []byte(token), tokenAAD(tenantID, platform, externalID)), nil
}

// Open returns the token sealed for one account.
func (s *Sealer) Open(sealed []byte, tenantID uuid.UUID, platform Platform, externalID string) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < 1+n || sealed[0] != sealVersion {
		return "", errCannotOpen
	}
	plain, err := s.aead.Open(nil, sealed[1:1+n], sealed[1+n:], tokenAAD(tenantID, platform, externalID))
	if err != nil {
		return "", errCannotOpen
	}
	return string(plain), nil
}
