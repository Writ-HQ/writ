package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestSettings(t *testing.T) {
	for in, want := range map[string]int{"": 10, " 4 ": 4, "1": 1} {
		if got, err := positive(in, 10); err != nil || got != want {
			t.Errorf("positive(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "-2", "many"} {
		if _, err := positive(in, 10); err == nil {
			t.Errorf("positive(%q) passed", in)
		}
	}
}

func TestRunNeedsADatabase(t *testing.T) {
	var out bytes.Buffer
	err := run(t.Context(), func(string) string { return "" }, &out)
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("run with no DATABASE_URL = %v", err)
	}
	err = run(t.Context(), func(k string) string {
		return map[string]string{"DATABASE_URL": "postgres://writ_app@localhost/writ", "WORKER_CONCURRENCY": "0"}[k]
	}, &out)
	if err == nil || !strings.Contains(err.Error(), "WORKER_CONCURRENCY") {
		t.Errorf("run with a bad concurrency = %v", err)
	}
}

func TestRunChecksTheMailSettings(t *testing.T) {
	var out bytes.Buffer
	err := run(t.Context(), func(k string) string {
		return map[string]string{"DATABASE_URL": "postgres://writ_app@localhost/writ", "MAIL_FROM": "mail@example.test"}[k]
	}, &out)
	for _, name := range []string{"MAIL_DIR", "PUBLIC_API_URL", "WEB_URL"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("run without %s = %v", name, err)
		}
	}
}
