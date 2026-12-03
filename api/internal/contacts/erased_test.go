package contacts

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Fictional keys.
var (
	keyOne = bytes.Repeat([]byte{0x01}, 32)
	keyTwo = bytes.Repeat([]byte{0x02}, 32)
)

func mustKey(t *testing.T, raw []byte) ErasureKey {
	t.Helper()
	k, err := NewErasureKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestFingerprintIsAKeyedMAC(t *testing.T) {
	tenant := uuid.MustParse("0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f")
	other := uuid.MustParse("0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e10")
	one, two := mustKey(t, keyOne), mustKey(t, keyTwo)
	const value = "alex@example.test"

	got := one.fingerprint(tenant, erasedEmail, value)
	if len(got) != sha256.Size {
		t.Fatalf("fingerprint is %d bytes", len(got))
	}
	// HMAC-SHA256 under the key, over the versioned label, the tenant, the
	// kind and the value.
	m := hmac.New(sha256.New, keyOne)
	m.Write([]byte("writ-erased-v2\x00"))
	m.Write(tenant[:])
	m.Write([]byte("email\x00" + value))
	if !bytes.Equal(got, m.Sum(nil)) {
		t.Error("fingerprint is not HMAC-SHA256 of label, tenant, kind and value")
	}
	if !bytes.Equal(got, one.fingerprint(tenant, erasedEmail, value)) {
		t.Error("the same key gives a different fingerprint")
	}
	// Another key, tenant or kind gives another fingerprint.
	for name, f := range map[string][]byte{
		"key":    two.fingerprint(tenant, erasedEmail, value),
		"tenant": one.fingerprint(other, erasedEmail, value),
		"kind":   one.fingerprint(tenant, erasedPhone, value),
	} {
		if bytes.Equal(got, f) {
			t.Errorf("another %s gives the same fingerprint", name)
		}
	}
	// It is none of the unkeyed hashes someone with the database could
	// compute: of the value alone, or the earlier SHA-256 of label,
	// tenant, kind and value.
	plain := sha256.Sum256([]byte(value))
	h := sha256.New()
	h.Write([]byte("writ-erased-v1\x00"))
	h.Write(tenant[:])
	h.Write([]byte("email\x00" + value))
	for name, unkeyed := range map[string][]byte{"value": plain[:], "v1": h.Sum(nil)} {
		if bytes.Equal(got, unkeyed) {
			t.Errorf("fingerprint equals the unkeyed hash of the %s", name)
		}
	}
}

func TestNoKeyNoFingerprints(t *testing.T) {
	ctx := t.Context()
	tenant := uuid.New()
	// The zero key is refused before the database is touched.
	if _, err := RememberErased(ctx, nil, ErasureKey{}, tenant, []uuid.UUID{uuid.New()}); !errors.Is(err, ErrNoErasureKey) {
		t.Errorf("RememberErased with no key = %v", err)
	}
	if _, _, err := MatchErased(ctx, nil, ErasureKey{}, tenant, []string{"alex@example.test"}, nil); !errors.Is(err, ErrNoErasureKey) {
		t.Errorf("MatchErased with no key = %v", err)
	}
	if _, err := holdsErasedValue(ctx, nil, ErasureKey{}, tenant, uuid.New()); !errors.Is(err, ErrNoErasureKey) {
		t.Errorf("holdsErasedValue with no key = %v", err)
	}
	if (ErasureKey{}).IsSet() {
		t.Error("the zero key is set")
	}
}

func TestErasureKeys(t *testing.T) {
	const good = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=" //nolint:gosec // fictional
	k, err := ParseErasureKey(" " + good + "\n")
	if err != nil || !k.IsSet() {
		t.Fatalf("ParseErasureKey = %v", err)
	}
	if !bytes.Equal(k.key, keyOne) {
		t.Error("the key was not decoded")
	}
	for name, in := range map[string]string{
		"empty": "", "short": "c2hvcnQ=", "not base64": "c2hvcnQ!!", "31 bytes": "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQ==",
	} {
		_, err := ParseErasureKey(in)
		if err == nil || !strings.Contains(err.Error(), "ERASURE_KEY") {
			t.Errorf("%s: ParseErasureKey = %v", name, err)
		}
		if err != nil && in != "" && strings.Contains(err.Error(), in) {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
	// It never prints.
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if s := fmt.Sprintf(format, k); strings.Contains(s, "AQEB") || strings.Contains(s, "\x01") {
			t.Errorf("%s prints the key: %q", format, s)
		}
	}
	// NewErasureKey keeps its own copy.
	raw := bytes.Repeat([]byte{0x03}, 32)
	k3 := mustKey(t, raw)
	raw[0] = 0
	if k3.key[0] != 0x03 {
		t.Error("NewErasureKey shares the caller's slice")
	}
}
