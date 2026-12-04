package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestRunRefusesBadArguments(t *testing.T) {
	env := func(string) string { return "" }
	tenant, person := "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f", "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e10"
	tests := []struct {
		args []string
		want string
	}{
		{nil, "usage"},
		{[]string{"delete"}, "usage"},
		{[]string{"retention", "now"}, "usage"},
		{[]string{"erase", "-tenant", tenant, "-person", person, "-reason", "Ticket 1", "extra"}, "usage"},
		{[]string{"erase", "-tenant", "x", "-person", person, "-reason", "Ticket 1"}, "-tenant"},
		{[]string{"erase", "-tenant", tenant, "-person", "", "-reason", "Ticket 1"}, "-person"},
		{[]string{"erase", "-tenant", tenant, "-person", person, "-reason", "Ticket 1"}, "ERASURE_KEY"},
		{[]string{"retention"}, "FILES_BUCKET or FILES_DIR"},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		err := run(t.Context(), tt.args, env, &out, time.Now)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("run(%q) = %v, want an error about %s", tt.args, err, tt.want)
		}
		if out.Len() != 0 {
			t.Errorf("run(%q) printed %q", tt.args, out.String())
		}
	}
}

func TestEraseNeedsTheErasureKey(t *testing.T) {
	args := []string{"erase", "-tenant", "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f", "-person", "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e10", "-reason", "Ticket 1"}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no key":     {map[string]string{}, "ERASURE_KEY: is required"},
		"short key":  {map[string]string{"ERASURE_KEY": "c2hvcnQ="}, "ERASURE_KEY: must be"},
		"not base64": {map[string]string{"ERASURE_KEY": "not base64!"}, "ERASURE_KEY: is not base64"},
		// With a key, the next things missing are the file store and the
		// database.
		"key":           {map[string]string{"ERASURE_KEY": "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="}, "FILES_BUCKET or FILES_DIR"},
		"key and files": {map[string]string{"ERASURE_KEY": "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=", "FILES_DIR": "TEMP"}, "DATABASE_URL"},
	} {
		if tc.env["FILES_DIR"] == "TEMP" {
			tc.env["FILES_DIR"] = t.TempDir()
		}
		var out bytes.Buffer
		err := run(t.Context(), args, func(k string) string { return tc.env[k] }, &out, time.Now)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: run = %v, want an error about %s", name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "c2hvcnQ") {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
	// Retention keeps no fingerprints, and does not need the key.
	err := run(t.Context(), []string{"retention"}, func(string) string { return "" }, &bytes.Buffer{}, time.Now)
	if err == nil || strings.Contains(err.Error(), "ERASURE_KEY") {
		t.Errorf("retention without a key = %v, want an error about the file store only", err)
	}
}
