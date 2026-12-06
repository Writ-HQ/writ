package scan

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

const bucket = "writ-staging-files-123456789012"

// scanEvent is a GuardDuty Malware Protection for S3 result as EventBridge
// delivers it to SQS (the shape in GuardDuty's documentation); ids are
// fictional.
func scanEvent(source, bucketName, key, scanStatus, result string) string {
	return `{"version":"0","id":"72c7d362-737a-6dce-fc78-9e27a0171419",` +
		`"detail-type":"GuardDuty Malware Protection Object Scan Result","source":"` + source + `",` +
		`"account":"123456789012","time":"2026-12-06T12:00:00Z","region":"ca-central-1",` +
		`"resources":["arn:aws:guardduty:ca-central-1:123456789012:malware-protection-plan/b4c7f464ab3a4EXAMPLE"],` +
		`"detail":{"schemaVersion":"1.0","scanStatus":"` + scanStatus + `","resourceType":"S3_OBJECT",` +
		`"s3ObjectDetails":{"bucketName":"` + bucketName + `","objectKey":"` + key + `","eTag":"ASIAI44QH8DHBEXAMPLE","versionId":null,"s3Throttled":false},` +
		`"scanResultDetails":{"scanResultStatus":"` + result + `","threats":null}}}`
}

const key = "tenants/0195a1b2-0000-7000-8000-00000000000a/cases/0195a1b2-0000-7000-8000-0000000000c1/0195a1b2-0000-7000-8000-000000000001.pdf"

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       Verdict
		ok         bool
	}{
		{"clean", scanEvent("aws.guardduty", bucket, key, "COMPLETED", "NO_THREATS_FOUND"), Clean, true},
		{"infected", scanEvent("aws.guardduty", bucket, key, "COMPLETED", "THREATS_FOUND"), Infected, true},
		{"unsupported", scanEvent("aws.guardduty", bucket, key, "COMPLETED", "UNSUPPORTED"), Failed, true},
		{"access denied", scanEvent("aws.guardduty", bucket, key, "COMPLETED", "ACCESS_DENIED"), Failed, true},
		{"skipped", scanEvent("aws.guardduty", bucket, key, "SKIPPED", "NO_THREATS_FOUND"), Failed, true},
		{"another bucket", scanEvent("aws.guardduty", "someone-elses-bucket", key, "COMPLETED", "NO_THREATS_FOUND"), "", false},
		{"another source", scanEvent("example.forged", bucket, key, "COMPLETED", "NO_THREATS_FOUND"), "", false},
		{"no key", scanEvent("aws.guardduty", bucket, "", "COMPLETED", "NO_THREATS_FOUND"), "", false},
		{"not JSON", "Hello", "", false},
	} {
		r, ok := Parse([]byte(tt.body), bucket)
		if ok != tt.ok || r.Verdict != tt.want || (ok && r.Key != key) {
			t.Errorf("%s: %+v, %v", tt.name, r, ok)
		}
	}
}

func TestHandle(t *testing.T) {
	var got []Result
	fail := false
	in := &Intake{Bucket: bucket, Logger: slog.New(slog.DiscardHandler), Record: func(_ context.Context, r Result) error {
		if fail {
			return errors.New("the database is down")
		}
		got = append(got, r)
		return nil
	}}
	if err := in.Handle(t.Context(), []byte(scanEvent("aws.guardduty", bucket, key, "COMPLETED", "THREATS_FOUND"))); err != nil {
		t.Fatal(err)
	}
	// Not a result: dropped (deleted from the queue), not recorded.
	if err := in.Handle(t.Context(), []byte(`{"source":"aws.s3"}`)); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (Result{Key: key, Verdict: Infected}) {
		t.Errorf("recorded %+v", got)
	}
	// Not recorded: stays in the queue.
	fail = true
	if err := in.Handle(t.Context(), []byte(scanEvent("aws.guardduty", bucket, key, "COMPLETED", "NO_THREATS_FOUND"))); err == nil {
		t.Error("a failure to record let the message go")
	}
}

func TestQueueURLFromEnv(t *testing.T) {
	env := func(url string) func(string) string {
		return func(k string) string {
			if k == "SCAN_RESULTS_QUEUE_URL" {
				return url
			}
			return ""
		}
	}
	queue := "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-scan-results"
	if got, err := QueueURLFromEnv(env(queue), true); err != nil || got != queue {
		t.Errorf("with a bucket = %q, %v", got, err)
	}
	if got, err := QueueURLFromEnv(env(""), false); err != nil || got != "" {
		t.Errorf("a folder = %q, %v", got, err)
	}
	for _, tt := range []struct {
		url    string
		bucket bool
		want   string
	}{
		{"", true, "is required with FILES_BUCKET"},
		{queue, false, "without FILES_BUCKET"},
		{"http://example.test/queue", true, "not an SQS queue URL"},
	} {
		if _, err := QueueURLFromEnv(env(tt.url), tt.bucket); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("QueueURLFromEnv(%q, %v) = %v", tt.url, tt.bucket, err)
		}
	}
}
