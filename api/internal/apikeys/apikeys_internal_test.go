package apikeys

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestWellFormed(t *testing.T) {
	good := Prefix + base64.RawURLEncoding.EncodeToString(make([]byte, secretBytes))
	if len(good) != tokenLength || !wellFormed(good) {
		t.Fatalf("a key as made is refused: %q", good)
	}
	for _, token := range []string{
		"",
		Prefix,
		good[:len(good)-1],
		good + "A",
		"wrat_" + good[len(Prefix):],
		Prefix + strings.Repeat("*", tokenLength-len(Prefix)),
		Prefix + strings.Repeat("=", tokenLength-len(Prefix)),
	} {
		if wellFormed(token) {
			t.Errorf("wellFormed(%q) = true", token)
		}
	}
	if IsKey("eyJhbGciOi.jwt") {
		t.Error("a JWT is taken for a key")
	}
}

func TestValidName(t *testing.T) {
	if got, err := validName("  Newsletter sync "); err != nil || got != "Newsletter sync" {
		t.Errorf("validName = %q, %v", got, err)
	}
	if _, err := validName(strings.Repeat("é", MaxNameRunes)); err != nil {
		t.Errorf("%d characters refused: %v", MaxNameRunes, err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("a", MaxNameRunes+1), "two\nlines", "tab\there", "bad\xffutf8"} {
		var invalid *InvalidError
		if _, err := validName(name); !errors.As(err, &invalid) || invalid.Field != "name" {
			t.Errorf("validName(%q) = %v", name, err)
		}
	}
}

func TestCursor(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	if got, err := decodeCursor(encodeCursor(id)); err != nil || got != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if got, err := decodeCursor(""); err != nil || got != uuid.Nil {
		t.Errorf("no cursor = %v, %v", got, err)
	}
	for _, c := range []string{"!!", "bm90LWEta2V5", encodeCursor(uuid.Nil)} {
		if _, err := decodeCursor(c); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) = %v", c, err)
		}
	}
}
