package contacts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// This file keeps people who were erased on request from coming back
// (decision 0021): erasing keeps a fingerprint of each of their email
// addresses and phone numbers, and an import skips a row, or a restore is
// refused, when one of its values matches a fingerprint and belongs to no
// one live.

// The kinds of value a fingerprint is of.
const (
	erasedEmail = "email"
	erasedPhone = "phone"
)

// fingerprintLabel starts every fingerprint's input. Its version changes
// with the key (decision 0021, "Rotating ERASURE_KEY").
const fingerprintLabel = "writ-erased-v2\x00"

// MinErasureKeyBytes is the shortest erasure key accepted.
const MinErasureKeyBytes = 32

// ErrNoErasureKey means no erasure key was configured, so erasures can be
// neither recorded nor checked. Nothing falls back to an unkeyed hash.
var ErrNoErasureKey = errors.New("contacts: no erasure key (ERASURE_KEY) is configured")

// ErasureKey is the secret that fingerprints are keyed with (ERASURE_KEY).
// It is never stored in the database, so that a copy of the database
// alone cannot be used to guess an erased person's addresses or numbers.
// The zero value has no key: every use of it fails with ErrNoErasureKey.
type ErasureKey struct {
	key []byte
}

// NewErasureKey returns raw as an erasure key. It must be at least
// MinErasureKeyBytes long.
func NewErasureKey(raw []byte) (ErasureKey, error) {
	if len(raw) < MinErasureKeyBytes {
		return ErasureKey{}, fmt.Errorf("ERASURE_KEY: must be at least %d random bytes in base64 (openssl rand -base64 32)", MinErasureKeyBytes)
	}
	return ErasureKey{key: append([]byte(nil), raw...)}, nil
}

// ParseErasureKey reads an erasure key in standard base64, as ERASURE_KEY
// holds it. An empty value is an error: the key is required wherever
// erasures are recorded or checked. The error never repeats the value.
func ParseErasureKey(encoded string) (ErasureKey, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return ErasureKey{}, errors.New("ERASURE_KEY: is required (at least 32 random bytes in base64: openssl rand -base64 32)")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ErasureKey{}, errors.New("ERASURE_KEY: is not base64 (openssl rand -base64 32)")
	}
	return NewErasureKey(raw)
}

// IsSet reports whether k holds a key.
func (k ErasureKey) IsSet() bool { return len(k.key) >= MinErasureKeyBytes }

// String keeps the key out of logs and error messages.
func (k ErasureKey) String() string { return "ErasureKey(redacted)" }

// GoString keeps the key out of %#v.
func (k ErasureKey) GoString() string { return k.String() }

// fingerprint is HMAC-SHA256, under the erasure key, of a versioned label,
// the tenant, the kind and the value (an email address in lower case, or
// a number in E.164 form). It keeps no value, one tenant's fingerprint
// means nothing in another, and without the key, which the database never
// holds, a fingerprint cannot be checked against guesses.
func (k ErasureKey) fingerprint(tenantID uuid.UUID, kind, value string) []byte {
	m := hmac.New(sha256.New, k.key)
	m.Write([]byte(fingerprintLabel))
	m.Write(tenantID[:])
	m.Write([]byte(kind + "\x00" + value))
	return m.Sum(nil)
}

// RememberErased keeps the fingerprints of every email address and phone
// number the people have or had, and returns how many were new. Only the
// purge tool calls it, inside database.WithPurge, before the people are
// purged.
func RememberErased(ctx context.Context, tx pgx.Tx, key ErasureKey, tenantID uuid.UUID, ids []uuid.UUID) (int64, error) {
	if !key.IsSet() {
		return 0, ErrNoErasureKey
	}
	if len(ids) == 0 {
		return 0, nil
	}
	q := contactsdb.New(tx)
	values, err := q.ErasedValuesOf(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("contacts: reading what to forget: %w", err)
	}
	if len(values) == 0 {
		return 0, nil
	}
	kinds := make([]string, len(values))
	prints := make([][]byte, len(values))
	for i, v := range values {
		kinds[i], prints[i] = v.Kind, key.fingerprint(tenantID, v.Kind, v.Value)
	}
	n, err := q.AddErasedFingerprints(ctx, contactsdb.AddErasedFingerprintsParams{Kinds: kinds, Fingerprints: prints})
	if err != nil {
		return 0, fmt.Errorf("contacts: keeping fingerprints: %w", err)
	}
	return n, nil
}

// MatchErased returns which of these email addresses (keyed in lower
// case) and phone numbers (E.164) belonged to someone erased on request
// in the tenant of tx. Whether someone live has the value too is for the
// caller to decide (see read in package imports, and erasedValuesOf).
func MatchErased(ctx context.Context, tx pgx.Tx, key ErasureKey, tenantID uuid.UUID, emails, numbers []string) (erasedEmails, erasedNumbers map[string]bool, err error) {
	if !key.IsSet() {
		return nil, nil, ErrNoErasureKey
	}
	erasedEmails, erasedNumbers = map[string]bool{}, map[string]bool{}
	type value struct{ kind, value string }
	byPrint := map[string]value{}
	var prints [][]byte
	add := func(kind, v string) {
		f := key.fingerprint(tenantID, kind, v)
		if _, ok := byPrint[string(f)]; !ok {
			byPrint[string(f)] = value{kind, v}
			prints = append(prints, f)
		}
	}
	for _, e := range emails {
		add(erasedEmail, strings.ToLower(e))
	}
	for _, n := range numbers {
		add(erasedPhone, n)
	}
	if len(prints) == 0 {
		return erasedEmails, erasedNumbers, nil
	}
	rows, err := contactsdb.New(tx).MatchErasedFingerprints(ctx, prints)
	if err != nil {
		return nil, nil, fmt.Errorf("contacts: matching erased people: %w", err)
	}
	for _, r := range rows {
		v, ok := byPrint[string(r.Fingerprint)]
		if !ok || v.kind != r.Kind {
			continue
		}
		if v.kind == erasedEmail {
			erasedEmails[v.value] = true
		} else {
			erasedNumbers[v.value] = true
		}
	}
	return erasedEmails, erasedNumbers, nil
}

// holdsErasedValue reports whether a deleted person about to be restored
// has an email address or phone number of someone erased on request that
// no live person has. The same rule as an import's (decision 0021): a
// value shared with someone live is theirs too, and is not held against
// the record; any other erased value is.
func holdsErasedValue(ctx context.Context, tx pgx.Tx, key ErasureKey, tenantID, personID uuid.UUID) (bool, error) {
	if !key.IsSet() {
		return false, ErrNoErasureKey
	}
	q := contactsdb.New(tx)
	emailRows, err := q.ListEmailsOf(ctx, []uuid.UUID{personID})
	if err != nil {
		return false, err
	}
	phoneRows, err := q.ListPhonesOf(ctx, []uuid.UUID{personID})
	if err != nil {
		return false, err
	}
	emails := make([]string, len(emailRows))
	for i, r := range emailRows {
		emails[i] = strings.ToLower(r.Email)
	}
	numbers := make([]string, len(phoneRows))
	for i, r := range phoneRows {
		numbers[i] = r.Number
	}
	erasedEmails, erasedNumbers, err := MatchErased(ctx, tx, key, tenantID, emails, numbers)
	if err != nil {
		return false, err
	}
	if len(erasedEmails) == 0 && len(erasedNumbers) == 0 {
		return false, nil
	}
	// The person is deleted, so they are not among the live people.
	liveEmails, livePhones, err := MatchExisting(ctx, tx, emails, numbers)
	if err != nil {
		return false, err
	}
	for e := range erasedEmails {
		if _, ok := liveEmails[e]; !ok {
			return true, nil
		}
	}
	for n := range erasedNumbers {
		if _, ok := livePhones[n]; !ok {
			return true, nil
		}
	}
	return false, nil
}
