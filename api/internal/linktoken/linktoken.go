// Package linktoken makes the tokens Writ puts in links it emails (to
// confirm a signup or a place on a shift, or to unsubscribe), and hashes
// those it is given back. Only the hash is stored: a token alone opens
// its link, and the database never holds one.
package linktoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// size is how many random bytes a token carries.
const size = 32

// New returns a token for a link and the hash to keep.
func New() (string, []byte, error) {
	var raw [size]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:]), sum[:], nil
}

// Hash returns the hash of a token from a link, or nil if it is not one
// New could have made.
func Hash(token string) []byte {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != size {
		return nil
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}
