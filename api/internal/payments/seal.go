package payments

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Sealer keeps the workspaces' Helcim API tokens and makes payment links
// (decision 0088). Both come from one key, PAYMENTS_TOKEN_KEY, which only
// the API and the worker have:
//
//   - A token is sealed with AES-GCM, bound to its workspace and account
//     row, so that the database alone cannot take payments and a token
//     copied to another row does not open.
//   - A link's token is the workspace's and payment's ids with an HMAC of
//     them. It is never stored, so it can be shown to the team again, and
//     a link cannot be guessed or changed to name another payment.
type Sealer struct {
	aead    cipher.AEAD
	linkKey []byte
}

// KeySize is the key's length in bytes.
const KeySize = 32

// sealVersion is the first byte of a sealed token, for changing the scheme
// or the key later.
const sealVersion byte = 1

// linkMACSize is how much of the HMAC a link carries: 128 bits.
const linkMACSize = 16

// linkTokenSize is a link token's length before base64: tenant, payment,
// MAC.
const linkTokenSize = 16 + 16 + linkMACSize

// NewSealer returns a Sealer with key, which must be KeySize bytes. The
// sealing key and the link key are derived from it, apart.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("payments: the token key must be %d bytes", KeySize)
	}
	sealKey, err := hkdf.Key(sha256.New, key, nil, "writ/payments/seal/v1", KeySize)
	if err != nil {
		return nil, err
	}
	linkKey, err := hkdf.Key(sha256.New, key, nil, "writ/payments/link/v1", KeySize)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(sealKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead, linkKey: linkKey}, nil
}

// ParseKey reads PAYMENTS_TOKEN_KEY: 32 bytes in base64.
func ParseKey(s string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != KeySize {
		return nil, errors.New("PAYMENTS_TOKEN_KEY: must be 32 bytes in base64 (openssl rand -base64 32)")
	}
	return raw, nil
}

var errCannotOpen = errors.New("payments: a Helcim token could not be opened (has PAYMENTS_TOKEN_KEY changed?)")

func tokenAAD(tenantID, accountID uuid.UUID) []byte {
	return []byte("writ/payments-token/v1/" + tenantID.String() + "/" + accountID.String())
}

// Seal returns token sealed for one account.
func (s *Sealer) Seal(token string, tenantID, accountID uuid.UUID) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{sealVersion}, nonce...)
	return s.aead.Seal(out, nonce, []byte(token), tokenAAD(tenantID, accountID)), nil
}

// Open returns the token sealed for one account.
func (s *Sealer) Open(sealed []byte, tenantID, accountID uuid.UUID) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < 1+n || sealed[0] != sealVersion {
		return "", errCannotOpen
	}
	plain, err := s.aead.Open(nil, sealed[1:1+n], sealed[1+n:], tokenAAD(tenantID, accountID))
	if err != nil {
		return "", errCannotOpen
	}
	return string(plain), nil
}

func (s *Sealer) linkMAC(tenantID, paymentID uuid.UUID) []byte {
	m := hmac.New(sha256.New, s.linkKey)
	m.Write(tenantID[:])
	m.Write(paymentID[:])
	return m.Sum(nil)[:linkMACSize]
}

// LinkToken returns the token for a payment's link.
func (s *Sealer) LinkToken(tenantID, paymentID uuid.UUID) string {
	b := make([]byte, 0, linkTokenSize)
	b = append(b, tenantID[:]...)
	b = append(b, paymentID[:]...)
	b = append(b, s.linkMAC(tenantID, paymentID)...)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseLink returns the workspace and payment a link's token names, or
// ErrNotFound for a token Writ did not make.
func (s *Sealer) ParseLink(token string) (tenantID, paymentID uuid.UUID, err error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != linkTokenSize {
		return uuid.Nil, uuid.Nil, ErrNotFound
	}
	copy(tenantID[:], b[:16])
	copy(paymentID[:], b[16:32])
	if !hmac.Equal(b[32:], s.linkMAC(tenantID, paymentID)) {
		return uuid.Nil, uuid.Nil, ErrNotFound
	}
	return tenantID, paymentID, nil
}
