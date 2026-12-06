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
	for _, name := range []string{"MAIL_DIR", "SES_CONFIGURATION_SET"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("run without a provider = %v; does not name %s", err, name)
		}
	}
	err = run(t.Context(), func(k string) string {
		return map[string]string{"DATABASE_URL": "postgres://writ_app@localhost/writ", "MAIL_FROM": "mail@example.test", "MAIL_DIR": "/tmp/mail"}[k]
	}, &out)
	for _, name := range []string{"PUBLIC_API_URL", "WEB_URL"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("run without %s = %v", name, err)
		}
	}
}

func TestRunChoosesOneMailProvider(t *testing.T) {
	ses := map[string]string{
		"DATABASE_URL":          "postgres://writ_app@localhost/writ",
		"MAIL_FROM":             "mail@example.test",
		"SES_CONFIGURATION_SET": "writ-staging",
		"SES_EVENTS_TOPIC_ARN":  "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events",
		"SES_EVENTS_QUEUE_URL":  "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events",
	}
	for name, tc := range map[string]struct {
		change map[string]string
		want   string
	}{
		"both providers":   {map[string]string{"MAIL_DIR": "/tmp/mail"}, "set one"},
		"SES without from": {map[string]string{"MAIL_FROM": ""}, "MAIL_FROM"},
		"SES in the US":    {map[string]string{"SES_REGION": "us-east-1"}, "SES_REGION"},
		"no queue":         {map[string]string{"SES_EVENTS_QUEUE_URL": ""}, "SES_EVENTS_QUEUE_URL"},
	} {
		m := map[string]string{}
		for k, v := range ses {
			m[k] = v
		}
		for k, v := range tc.change {
			m[k] = v
		}
		var out bytes.Buffer
		err := run(t.Context(), func(k string) string { return m[k] }, &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: run = %v, want an error naming %q", name, err, tc.want)
		}
	}
}

func TestRunNeedsTheErasureKey(t *testing.T) {
	for name, tc := range map[string]struct {
		key  string
		want string
	}{
		"no key":    {"", "ERASURE_KEY: is required"},
		"short key": {"c2hvcnQ=", "ERASURE_KEY: must be"},
	} {
		var out bytes.Buffer
		err := run(t.Context(), func(k string) string {
			return map[string]string{"DATABASE_URL": "postgres://writ_app@localhost/writ", "ERASURE_KEY": tc.key}[k]
		}, &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: run = %v, want an error about %s", name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "c2hvcnQ") {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
}

func TestRunNeedsAFileStore(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL": "postgres://writ_app@localhost/writ",
		"ERASURE_KEY":  "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=",
	}
	err := run(t.Context(), func(k string) string { return env[k] }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "FILES_BUCKET or FILES_DIR") {
		t.Errorf("run without a file store = %v", err)
	}
	env["FILES_DIR"], env["FILES_BUCKET"] = t.TempDir(), "writ-staging-files"
	err = run(t.Context(), func(k string) string { return env[k] }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "set one") {
		t.Errorf("run with two file stores = %v", err)
	}
	// With a bucket, documents wait for the malware scan's results: the
	// worker does not start without the queue they arrive on.
	delete(env, "FILES_DIR")
	err = run(t.Context(), func(k string) string { return env[k] }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "SCAN_RESULTS_QUEUE_URL") {
		t.Errorf("run with a bucket and no scan results = %v", err)
	}
	env["FILES_DIR"], env["SCAN_RESULTS_QUEUE_URL"] = t.TempDir(), "https://sqs.ca-central-1.amazonaws.com/123456789012/q"
	delete(env, "FILES_BUCKET")
	err = run(t.Context(), func(k string) string { return env[k] }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "SCAN_RESULTS_QUEUE_URL") {
		t.Errorf("run with scan results and a folder = %v", err)
	}
}
