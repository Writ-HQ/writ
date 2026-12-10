package stripehook

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidSignature(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"id":"evt_1"}`)
	good := Sign(body, "whsec_a", now)
	for name, c := range map[string]struct {
		header string
		body   []byte
		want   bool
	}{
		"signed":                   {good, body, true},
		"another body":             {good, []byte(`{"id":"evt_2"}`), false},
		"another secret":           {Sign(body, "whsec_b", now), body, false},
		"six minutes old":          {Sign(body, "whsec_a", now.Add(-6*time.Minute)), body, false},
		"six minutes ahead":        {Sign(body, "whsec_a", now.Add(6*time.Minute)), body, false},
		"four minutes old":         {Sign(body, "whsec_a", now.Add(-4*time.Minute)), body, true},
		"one of two signatures":    {good + ",v1=00ff", body, true},
		"a rolled secret's first":  {strings.Replace(good, "v1=", "v1=00ff,v1=", 1), body, true},
		"only v0":                  {strings.Replace(good, "v1=", "v0=", 1), body, false},
		"no time":                  {good[strings.Index(good, ",")+1:], body, false},
		"empty":                    {"", body, false},
		"not a time":               {"t=soon," + good[strings.Index(good, ",")+1:], body, false},
		"spaces Stripe never adds": {strings.ReplaceAll(good, ",", ", "), body, true},
	} {
		if got := ValidSignature(c.body, c.header, "whsec_a", now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestRead(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for name, c := range map[string]struct {
		body string
		want error
	}{
		"an event":       {`{"id":"evt_1","type":"invoice.paid","created":1,"data":{"object":{"id":"in_1"}}}`, nil},
		"not JSON":       {`evt_1`, ErrBadEvent},
		"another id":     {`{"id":"ch_1","type":"invoice.paid","data":{"object":{}}}`, ErrBadEvent},
		"no type":        {`{"id":"evt_1","data":{"object":{}}}`, ErrBadEvent},
		"no data object": {`{"id":"evt_1","type":"invoice.paid"}`, ErrBadEvent},
	} {
		body := []byte(c.body)
		e, err := Read(body, Sign(body, "whsec_a", now), "whsec_a", now)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if c.want == nil && (e.ID != "evt_1" || e.Type != "invoice.paid" || e.Created != 1) {
			t.Errorf("%s: read %+v", name, e)
		}
	}
	body := []byte(`{"id":"evt_1","type":"invoice.paid","data":{"object":{}}}`)
	if _, err := Read(body, Sign(body, "whsec_b", now), "whsec_a", now); !errors.Is(err, ErrBadSignature) {
		t.Errorf("another secret: %v", err)
	}
}
