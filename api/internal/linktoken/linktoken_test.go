package linktoken

import (
	"bytes"
	"strings"
	"testing"
)

func TestTokens(t *testing.T) {
	token, hash, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || len(hash) != 32 || !bytes.Equal(Hash(token), hash) {
		t.Errorf("token %q, hash %x, rehashed %x", token, hash, Hash(token))
	}
	other, _, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if other == token || bytes.Equal(Hash(other), hash) {
		t.Error("two tokens are the same")
	}
	for _, bad := range []string{"", "x", token + "x", token[:len(token)-1], strings.Repeat("A", 42) + "!", token + "=="} {
		if Hash(bad) != nil {
			t.Errorf("Hash(%q) is not nil", bad)
		}
	}
}
