package activities

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValues(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ok := values{kind: KindCall, summary: "  A call  ", details: " Line one\nLine two\t ", occurredAt: now.Add(time.Minute)}
	got, err := ok.valid(now)
	if err != nil || got.summary != "A call" || got.details != "Line one\nLine two" {
		t.Errorf("valid = %+v, %v", got, err)
	}
	for field, v := range map[string]values{
		"kind":         {kind: "lunch", summary: "x", occurredAt: now},
		"summary":      {kind: KindNote, summary: " ", occurredAt: now},
		"summary ":     {kind: KindNote, summary: "a\tb", occurredAt: now},
		"summary  ":    {kind: KindNote, summary: strings.Repeat("é", MaxSummaryRunes+1), occurredAt: now},
		"details":      {kind: KindNote, summary: "x", details: strings.Repeat("a", MaxDetailsRunes+1), occurredAt: now},
		"details ":     {kind: KindNote, summary: "x", details: "bell\a", occurredAt: now},
		"occurred_at":  {kind: KindNote, summary: "x", occurredAt: now.Add(FutureSlack + time.Second)},
		"occurred_at ": {kind: KindNote, summary: "x", occurredAt: time.Date(1899, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		_, err := v.valid(now)
		var invalid *InvalidError
		if !errors.As(err, &invalid) || invalid.Field != strings.TrimSpace(field) {
			t.Errorf("%s: err = %v", field, err)
		}
	}
}
