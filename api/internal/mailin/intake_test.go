package mailin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/Writ-HQ/writ/api/internal/messaging/ses"
	"github.com/Writ-HQ/writ/api/internal/messaging/ses/sestest"
)

const (
	testTopic  = "arn:aws:sns:ca-central-1:123456789012:writ-inbound"
	testBucket = "writ-test-inbound"
)

type fakeObjects struct {
	objects map[string][]byte
	deleted []string
}

func (f *fakeObjects) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	b, ok := f.objects[aws.ToString(in.Key)]
	if !ok || aws.ToString(in.Bucket) != testBucket {
		return nil, &s3types.NoSuchKey{}
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func (f *fakeObjects) DeleteObject(_ context.Context, in *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	f.deleted = append(f.deleted, aws.ToString(in.Key))
	delete(f.objects, aws.ToString(in.Key))
	return &s3.DeleteObjectOutput{}, nil
}

func receiptNotification(t *testing.T, bucket, key string) string {
	t.Helper()
	n := map[string]any{
		"notificationType": "Received",
		"receipt": map[string]any{
			"recipients":   []string{"riverside-abc@cases.example.ca"},
			"spfVerdict":   map[string]string{"status": "PASS"},
			"dkimVerdict":  map[string]string{"status": "GRAY"},
			"dmarcVerdict": map[string]string{"status": "GRAY"},
			"virusVerdict": map[string]string{"status": "PASS"},
			"action":       map[string]string{"type": "S3", "bucketName": bucket, "objectKey": key, "topicArn": testTopic},
		},
	}
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func body(t *testing.T, e ses.Envelope) []byte {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSESIntake(t *testing.T) {
	sns := sestest.New(t)
	objects := &fakeObjects{objects: map[string][]byte{"in/abc": []byte("raw message")}}
	var got []Inbound
	fail := false
	in := &SESIntake{
		TopicARN: testTopic, Verifier: sns.Verifier(), Objects: objects, Bucket: testBucket, Logger: slog.New(slog.DiscardHandler),
		Receive: func(_ context.Context, m Inbound) error {
			if fail {
				return errors.New("database down")
			}
			got = append(got, m)
			return nil
		},
	}
	note := func(bucket, key string) []byte {
		return body(t, sns.Sign(t, ses.Envelope{
			Type: "Notification", MessageID: "m1", TopicARN: testTopic, Message: receiptNotification(t, bucket, key),
			Timestamp: "2026-12-03T15:04:05.000Z",
		}))
	}
	ctx := context.Background()

	// Not handled: stays in the bucket and the queue.
	fail = true
	if err := in.Handle(ctx, note(testBucket, "in/abc")); err == nil || len(objects.deleted) != 0 {
		t.Fatalf("a failure: %v, deleted %v", err, objects.deleted)
	}
	fail = false
	if err := in.Handle(ctx, note(testBucket, "in/abc")); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[0].Raw) != "raw message" || !slices.Equal(got[0].Recipients, []string{"riverside-abc@cases.example.ca"}) ||
		got[0].Verdicts != (Verdicts{SPF: "PASS", DKIM: "GRAY", DMARC: "GRAY", Virus: "PASS"}) {
		t.Fatalf("got %+v", got)
	}
	if !slices.Equal(objects.deleted, []string{"in/abc"}) {
		t.Fatalf("deleted %v", objects.deleted)
	}
	// Offered again after it was handled: gone from the bucket, dropped.
	if err := in.Handle(ctx, note(testBucket, "in/abc")); err != nil || len(got) != 1 {
		t.Fatalf("again: %v, %d", err, len(got))
	}
	// Another bucket: dropped unread.
	objects.objects["in/x"] = []byte("x")
	if err := in.Handle(ctx, note("someone-elses", "in/x")); err != nil || len(got) != 1 {
		t.Fatalf("other bucket: %v, %d", err, len(got))
	}

	// Forged: not deleted, offered again.
	forged := sns.Sign(t, ses.Envelope{Type: "Notification", MessageID: "m2", TopicARN: testTopic, Message: receiptNotification(t, testBucket, "in/x"), Timestamp: "2026-12-03T15:04:05.000Z"})
	forged.Message = receiptNotification(t, testBucket, "in/y")
	if err := in.Handle(ctx, body(t, forged)); err == nil {
		t.Fatal("a forged message was accepted")
	}
	// Another topic: dropped unverified.
	other := ses.Envelope{Type: "Notification", MessageID: "m3", TopicARN: "arn:aws:sns:ca-central-1:123456789012:other", Message: "{}"}
	if err := in.Handle(ctx, body(t, other)); err != nil {
		t.Fatal(err)
	}
	if err := in.Handle(ctx, []byte("not json")); err == nil {
		t.Fatal("not SNS was accepted")
	}
	if len(got) != 1 {
		t.Fatalf("got %d", len(got))
	}
}

func TestDirIntake(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), crlf(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("1.eml", "From: sam@example.ca\nTo: Office <riverside-abc@cases.example.ca>\nCc: other@example.ca\nSubject: x\n\nbody\n")
	write("2.eml", "From: sam@example.ca\nTo: fails@cases.example.ca\nSubject: y\n\nbody\n")
	write("note.txt", "not mail")
	var got []Inbound
	in := &DirIntake{Dir: dir, Logger: slog.New(slog.DiscardHandler), Receive: func(_ context.Context, m Inbound) error {
		if m.Recipients[0] == "fails@cases.example.ca" {
			return errors.New("try again")
		}
		got = append(got, m)
		return nil
	}}
	in.Once(context.Background())
	if len(got) != 1 || !slices.Equal(got[0].Recipients, []string{"riverside-abc@cases.example.ca", "other@example.ca"}) || !got[0].Verdicts.Trusted() {
		t.Fatalf("got %+v", got)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	for i := range left {
		left[i] = filepath.Base(left[i])
	}
	if !slices.Equal(left, []string{"2.eml", "note.txt"}) {
		t.Fatalf("left %v", left)
	}
}
