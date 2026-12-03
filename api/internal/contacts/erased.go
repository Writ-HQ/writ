package contacts

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// This file keeps people who were erased on request from coming back
// (decision 0021): erasing keeps a fingerprint of each of their email
// addresses and phone numbers, and an import skips a row that matches one
// unless the person is already known again.

// The kinds of value a fingerprint is of.
const (
	erasedEmail = "email"
	erasedPhone = "phone"
)

// fingerprint is SHA-256 over a fixed label, the tenant, the kind and the
// value (an email address in lower case, or a number in E.164 form). It
// keeps no value, and one tenant's fingerprint means nothing in another.
// It is not secret from someone who can read the database and guess
// addresses; it is there so that an erased person is not added back, not
// to hide that one was.
func fingerprint(tenantID uuid.UUID, kind, value string) []byte {
	h := sha256.New()
	h.Write([]byte("writ-erased-v1\x00"))
	h.Write(tenantID[:])
	h.Write([]byte(kind + "\x00" + value))
	return h.Sum(nil)
}

// RememberErased keeps the fingerprints of every email address and phone
// number the people have or had, and returns how many were new. Only the
// purge tool calls it, inside database.WithPurge, before the people are
// purged.
func RememberErased(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, ids []uuid.UUID) (int64, error) {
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
		kinds[i], prints[i] = v.Kind, fingerprint(tenantID, v.Kind, v.Value)
	}
	n, err := q.AddErasedFingerprints(ctx, contactsdb.AddErasedFingerprintsParams{Kinds: kinds, Fingerprints: prints})
	if err != nil {
		return 0, fmt.Errorf("contacts: keeping fingerprints: %w", err)
	}
	return n, nil
}

// MatchErased returns which of these email addresses (keyed in lower
// case) and phone numbers (E.164) belonged to someone erased on request
// in the tenant of tx.
func MatchErased(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, emails, numbers []string) (erasedEmails, erasedNumbers map[string]bool, err error) {
	erasedEmails, erasedNumbers = map[string]bool{}, map[string]bool{}
	type value struct{ kind, value string }
	byPrint := map[string]value{}
	var prints [][]byte
	add := func(kind, v string) {
		f := fingerprint(tenantID, kind, v)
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
