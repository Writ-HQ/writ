package tasks

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

func TestCursor(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	got, err := decodeCursor(encodeCursor(id))
	if err != nil || got != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if got, err := decodeCursor(""); err != nil || got != uuid.Nil {
		t.Errorf("no cursor = %v, %v", got, err)
	}
	for _, bad := range []string{"!!", "c2hvcnQ", encodeCursor(uuid.Nil)} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestValidTitle(t *testing.T) {
	if got, err := validTitle("  Call back  "); err != nil || got != "Call back" {
		t.Errorf("trimmed = %q, %v", got, err)
	}
	for _, bad := range []string{"", "   ", "two\nlines", "tab\there", strings.Repeat("é", MaxTitleRunes+1)} {
		var inv *InvalidError
		if _, err := validTitle(bad); !errors.As(err, &inv) || inv.Field != "title" {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
	if _, err := validTitle(strings.Repeat("é", MaxTitleRunes)); err != nil {
		t.Errorf("the longest title: %v", err)
	}
}

func TestValidNotes(t *testing.T) {
	if _, err := validNotes("Line one\nLine two"); err != nil {
		t.Errorf("notes over lines: %v", err)
	}
	if _, err := validNotes(strings.Repeat("a", MaxNotesRunes+1)); err == nil {
		t.Error("notes too long were accepted")
	}
}

func TestDays(t *testing.T) {
	d := dayOf(&openapi_types.Date{Time: time.Date(2030, 6, 15, 0, 0, 0, 0, time.FixedZone("x", -4*3600))})
	if d == nil || !d.Equal(time.Date(2030, 6, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("dayOf = %v", d)
	}
	for _, bad := range []time.Time{time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if err := validDay(&bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
	if err := validDay(nil); err != nil {
		t.Errorf("no day: %v", err)
	}
}
