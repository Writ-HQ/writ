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

// Settings choose how this process reaches Meta.
type Settings struct {
	// Dir turns on the stand-in, which writes to it (SOCIAL_DIR).
	Dir string
	// AppID and AppSecret turn on the Graph API client (META_APP_ID,
	// META_APP_SECRET), at GraphVersion (META_GRAPH_VERSION, default
	// DefaultGraphVersion).
	AppID        string
	AppSecret    string
	GraphVersion string
	// TokenKey seals the Pages' tokens (SOCIAL_TOKEN_KEY: 32 bytes in
	// base64), needed with either.
	TokenKey string
}

// Setup returns Meta and the Sealer from settings: the stand-in with
// SOCIAL_DIR, the Graph API client with META_APP_ID, and neither (both
// nil) with neither. Settings that are only half there are an error, so
// that a process does not start with social features half working.
func Setup(s Settings) (Meta, *Sealer, error) {
	var errs []error
	switch {
	case s.Dir != "" && s.AppID != "":
		return nil, nil, errors.New("SOCIAL_DIR and META_APP_ID: set one, not both (the stand-in or the real Meta app)")
	case s.Dir == "" && s.AppID == "":
		if s.GraphVersion != "" && !ValidGraphVersion(s.GraphVersion) {
			return nil, nil, errors.New("META_GRAPH_VERSION: must look like v27.0")
		}
		return nil, nil, nil
	case s.AppID != "":
		if !validAppID(s.AppID) {
			errs = append(errs, errors.New("META_APP_ID: must be the Meta app's id, a number"))
		}
		if s.AppSecret == "" {
			errs = append(errs, errors.New("META_APP_SECRET: is required with META_APP_ID"))
		}
		if s.GraphVersion != "" && !ValidGraphVersion(s.GraphVersion) {
			errs = append(errs, errors.New("META_GRAPH_VERSION: must look like v27.0"))
		}
	}
	raw, err := base64.StdEncoding.DecodeString(s.TokenKey)
	if err != nil || len(raw) != KeySize {
		errs = append(errs, errors.New("SOCIAL_TOKEN_KEY: must be 32 bytes in base64 (openssl rand -base64 32), with SOCIAL_DIR or META_APP_ID"))
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	sealer, err := NewSealer(raw)
	if err != nil {
		return nil, nil, err
	}
	if s.Dir != "" {
		return StandIn{Dir: s.Dir}, sealer, nil
	}
	return NewGraph(s.AppID, s.AppSecret, s.GraphVersion), sealer, nil
}

// Mode names which Meta Setup chose, for logging at start-up: off,
// stand-in or graph.
func Mode(m Meta) string {
	switch m.(type) {
	case nil:
		return "off"
	case StandIn:
		return "stand-in"
	case *Graph:
		return "graph"
	}
	return "other"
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
