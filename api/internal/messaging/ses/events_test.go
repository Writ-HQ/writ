package ses

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // signing test messages as SNS's SignatureVersion 1 does.
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

const (
	testTopic   = "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events"
	testCertURL = "https://sns.ca-central-1.amazonaws.com/SimpleNotificationService-example.pem"
)

// fakeSNS signs messages as SNS does, with a key made for the test, and
// answers the verifier's requests in place of SNS's host: no network.
type fakeSNS struct {
	key     *rsa.PrivateKey
	certPEM []byte

	mu   sync.Mutex
	gets []string
}

func newFakeSNS(t *testing.T) *fakeSNS {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.ca-central-1.amazonaws.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeSNS{key: key, certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// RoundTrip serves the certificate and the subscribe link.
func (f *fakeSNS) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.gets = append(f.gets, r.URL.String())
	f.mu.Unlock()
	body := []byte("<ConfirmSubscriptionResponse/>")
	if r.URL.String() == testCertURL {
		body = f.certPEM
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func (f *fakeSNS) verifier() *Verifier {
	return NewVerifier("ca-central-1", &http.Client{Transport: f})
}

// sign signs e with the given signature version.
func (f *fakeSNS) sign(t *testing.T, e Envelope, version string) Envelope {
	t.Helper()
	e.SignatureVersion, e.SigningCertURL = version, testCertURL
	s, err := stringToSign(e)
	if err != nil {
		t.Fatal(err)
	}
	var sum []byte
	algo := crypto.SHA256
	if version == "1" {
		h := sha1.Sum([]byte(s)) //nolint:gosec // see the import.
		sum, algo = h[:], crypto.SHA1
	} else {
		h := sha256.Sum256([]byte(s))
		sum = h[:]
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, algo, sum)
	if err != nil {
		t.Fatal(err)
	}
	e.Signature = base64.StdEncoding.EncodeToString(sig)
	return e
}

func notification(message string) Envelope {
	return Envelope{
		Type: "Notification", MessageID: "5c1b2f6e-0000-4000-8000-000000000001", TopicARN: testTopic,
		Message: message, Timestamp: "2026-12-03T15:04:05.000Z",
	}
}

func TestVerify(t *testing.T) {
	f := newFakeSNS(t)
	v := f.verifier()
	subject := "Amazon SES Email Event Notification"
	for _, version := range []string{"1", "2"} {
		e := f.sign(t, notification(`{"eventType":"Delivery"}`), version)
		if err := v.Verify(t.Context(), e); err != nil {
			t.Errorf("version %s: %v", version, err)
		}
		withSubject := notification(`{"eventType":"Delivery"}`)
		withSubject.Subject = &subject
		if err := v.Verify(t.Context(), f.sign(t, withSubject, version)); err != nil {
			t.Errorf("version %s with a subject: %v", version, err)
		}
	}
	// The certificate is fetched once.
	if len(f.gets) != 1 {
		t.Errorf("fetched %d times: %v", len(f.gets), f.gets)
	}

	good := f.sign(t, notification(`{"eventType":"Bounce"}`), "2")
	for name, change := range map[string]func(*Envelope){
		"changed message":   func(e *Envelope) { e.Message = `{"eventType":"Complaint"}` },
		"changed topic":     func(e *Envelope) { e.TopicARN += "x" },
		"added subject":     func(e *Envelope) { s := "x"; e.Subject = &s },
		"version 3":         func(e *Envelope) { e.SignatureVersion = "3" },
		"wrong version":     func(e *Envelope) { e.SignatureVersion = "1" },
		"not base64":        func(e *Envelope) { e.Signature = "%%%" },
		"no signature":      func(e *Envelope) { e.Signature = "" },
		"http certificate":  func(e *Envelope) { e.SigningCertURL = "http://sns.ca-central-1.amazonaws.com/x.pem" },
		"other host":        func(e *Envelope) { e.SigningCertURL = "https://sns.ca-central-1.amazonaws.com.example.test/x.pem" },
		"other region":      func(e *Envelope) { e.SigningCertURL = "https://sns.us-east-1.amazonaws.com/x.pem" },
		"user in host":      func(e *Envelope) { e.SigningCertURL = "https://evil@sns.ca-central-1.amazonaws.com/x.pem" },
		"not a .pem":        func(e *Envelope) { e.SigningCertURL = "https://sns.ca-central-1.amazonaws.com/x.txt" },
		"unknown type":      func(e *Envelope) { e.Type = "Other" },
		"another's key":     func(e *Envelope) { *e = newFakeSNS(t).sign(t, *e, "2") },
		"lookalike s3 host": func(e *Envelope) { e.SigningCertURL = "https://s3.amazonaws.com/sns.ca-central-1.amazonaws.com/x.pem" },
	} {
		e := good
		change(&e)
		if err := v.Verify(t.Context(), e); !errors.Is(err, errBadSignature) {
			t.Errorf("%s: error = %v, want a bad signature", name, err)
		}
	}
	// Only SNS's host was ever asked for anything (another's key reuses
	// the same address, and the cached certificate).
	for _, u := range f.gets {
		if u != testCertURL {
			t.Errorf("fetched %s", u)
		}
	}
}

// memQueue is an SQS queue in memory.
type memQueue struct {
	mu       sync.Mutex
	messages []string
	deleted  []string
	receives int
}

func (q *memQueue) ReceiveMessage(ctx context.Context, _ *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.receives++
	if len(q.messages) == 0 {
		// A long poll that finds nothing.
		q.mu.Unlock()
		<-ctx.Done()
		q.mu.Lock()
		return nil, ctx.Err()
	}
	out := &sqs.ReceiveMessageOutput{}
	for i, body := range q.messages {
		handle := "handle-" + string(rune('a'+i))
		out.Messages = append(out.Messages, sqstypes.Message{Body: aws.String(body), ReceiptHandle: aws.String(handle), MessageId: aws.String(handle)})
	}
	q.messages = nil
	return out, nil
}

func (q *memQueue) DeleteMessage(_ context.Context, in *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.deleted = append(q.deleted, aws.ToString(in.ReceiptHandle))
	return &sqs.DeleteMessageOutput{}, nil
}

type intakeFixture struct {
	sns     *fakeSNS
	intake  *Intake
	applied []messaging.Event
	logs    *bytes.Buffer
	fail    error
}

func newIntake(t *testing.T) *intakeFixture {
	t.Helper()
	fx := &intakeFixture{sns: newFakeSNS(t), logs: &bytes.Buffer{}}
	fx.intake = &Intake{
		QueueURL: "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events", TopicARN: testTopic,
		Verifier: fx.sns.verifier(),
		Apply: func(_ context.Context, events []messaging.Event) error {
			if fx.fail != nil {
				return fx.fail
			}
			fx.applied = append(fx.applied, events...)
			return nil
		},
		Logger: slog.New(slog.NewJSONHandler(fx.logs, nil)),
	}
	return fx
}

func (fx *intakeFixture) body(t *testing.T, e Envelope) []byte {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var (
	tenantID    = uuid.MustParse("8f0b8c1e-6c1c-4d2a-9a51-0d6f3b3f1a11")
	recipientID = uuid.MustParse("c3f9e0a1-7b2d-4e8f-9c3a-1d2e3f4a5b33")
)

// sesRecord is an SES event record as event publishing writes it, with
// fictional addresses.
func sesRecord(eventType, detail string) string {
	return `{"eventType":"` + eventType + `","mail":{"timestamp":"2026-12-03T15:00:00.000Z","source":"mail@example.test",` +
		`"messageId":"0100018c-example","destination":["alex@example.test"],"tags":{"ses:configuration-set":["writ-staging"],` +
		`"tenant":["` + tenantID.String() + `"],"mailing":["2b1d0c84-5d43-4a52-8a4e-9f0e6c1c7b22"],"recipient":["` + recipientID.String() + `"]}}` +
		detail + `}`
}

func TestParseEvent(t *testing.T) {
	at := time.Date(2026, 12, 3, 15, 1, 2, 345e6, time.UTC)
	for _, tc := range []struct {
		name   string
		record string
		want   *messaging.Event
	}{
		{"permanent bounce", sesRecord("Bounce", `,"bounce":{"bounceType":"Permanent","bounceSubType":"General","bouncedRecipients":[{"emailAddress":"alex@example.test"}],"timestamp":"2026-12-03T15:01:02.345Z","feedbackId":"x"}`),
			&messaging.Event{Kind: messaging.EventBounced, Permanent: true, At: at}},
		{"bounce on the suppression list", sesRecord("Bounce", `,"bounce":{"bounceType":"Permanent","bounceSubType":"OnAccountSuppressionList","timestamp":"2026-12-03T15:01:02.345Z"}`),
			&messaging.Event{Kind: messaging.EventBounced, Permanent: true, At: at}},
		{"transient bounce", sesRecord("Bounce", `,"bounce":{"bounceType":"Transient","bounceSubType":"MailboxFull","timestamp":"2026-12-03T15:01:02.345Z"}`),
			&messaging.Event{Kind: messaging.EventBounced, Permanent: false, At: at}},
		{"complaint", sesRecord("Complaint", `,"complaint":{"complainedRecipients":[{"emailAddress":"alex@example.test"}],"timestamp":"2026-12-03T15:01:02.345Z","complaintSubType":null,"complaintFeedbackType":"abuse"}`),
			&messaging.Event{Kind: messaging.EventComplained, At: at}},
		{"complaint from the suppression list", sesRecord("Complaint", `,"complaint":{"timestamp":"2026-12-03T15:01:02.345Z","complaintSubType":"OnAccountSuppressionList"}`), nil},
		{"delivery", sesRecord("Delivery", `,"delivery":{"timestamp":"2026-12-03T15:01:02.345Z","recipients":["alex@example.test"]}`),
			&messaging.Event{Kind: messaging.EventDelivered, At: at}},
		// Opens are never counted, even if a configuration set reports them.
		{"open", sesRecord("Open", `,"open":{"timestamp":"2026-12-03T15:01:02.345Z"}`), nil},
		{"click", sesRecord("Click", `,"click":{"timestamp":"2026-12-03T15:01:02.345Z","link":"https://example.test"}`), &messaging.Event{Kind: messaging.EventClicked, At: at}},
		{"send", sesRecord("Send", `,"send":{}`), nil},
		{"delay", sesRecord("DeliveryDelay", `,"deliveryDelay":{"timestamp":"2026-12-03T15:01:02.345Z"}`), nil},
		{"test message (no recipient)", strings.Replace(sesRecord("Delivery", `,"delivery":{"timestamp":"x"}`), `,"recipient":["`+recipientID.String()+`"]`, "", 1), nil},
		{"not json", "nope", nil},
	} {
		got, ok := ParseEvent([]byte(tc.record))
		if tc.want == nil {
			if ok {
				t.Errorf("%s: parsed as %+v", tc.name, got)
			}
			continue
		}
		want := *tc.want
		want.TenantID, want.RecipientID = tenantID, recipientID
		if !ok || got != want {
			t.Errorf("%s: got %+v (%v), want %+v", tc.name, got, ok, want)
		}
	}
	// A time SES wrote oddly is left for ApplyEvents to take as now.
	got, ok := ParseEvent([]byte(sesRecord("Delivery", `,"delivery":{"timestamp":"yesterday"}`)))
	if !ok || !got.At.IsZero() {
		t.Errorf("odd time: %+v", got)
	}
}

func TestIntakeRecordsBouncesAndComplaints(t *testing.T) {
	fx := newIntake(t)
	bounce := fx.sns.sign(t, notification(sesRecord("Bounce", `,"bounce":{"bounceType":"Permanent","bounceSubType":"NoEmail","bouncedRecipients":[{"emailAddress":"alex@example.test"}],"timestamp":"2026-12-03T15:01:02.345Z"}`)), "2")
	complaint := fx.sns.sign(t, notification(sesRecord("Complaint", `,"complaint":{"complainedRecipients":[{"emailAddress":"alex@example.test"}],"timestamp":"2026-12-03T15:01:02.345Z"}`)), "1")
	for _, e := range []Envelope{bounce, complaint} {
		if err := fx.intake.Handle(t.Context(), fx.body(t, e)); err != nil {
			t.Fatal(err)
		}
	}
	if len(fx.applied) != 2 || fx.applied[0].Kind != messaging.EventBounced || !fx.applied[0].Permanent ||
		fx.applied[1].Kind != messaging.EventComplained || fx.applied[1].RecipientID != recipientID {
		t.Errorf("applied = %+v", fx.applied)
	}
	if strings.Contains(fx.logs.String(), "example.test") {
		t.Errorf("the log names an address: %s", fx.logs)
	}

	// A message that cannot be recorded now stays in the queue.
	fx.fail = errors.New("database down")
	if err := fx.intake.Handle(t.Context(), fx.body(t, bounce)); err == nil {
		t.Error("a failure to record was not reported")
	}
}

func TestIntakeRefusesWhatIsNotFromSNS(t *testing.T) {
	fx := newIntake(t)
	forged := notification(sesRecord("Complaint", `,"complaint":{"timestamp":"2026-12-03T15:01:02.345Z"}`))
	forged.SignatureVersion, forged.SigningCertURL, forged.Signature = "2", testCertURL, base64.StdEncoding.EncodeToString([]byte("forged"))
	if err := fx.intake.Handle(t.Context(), fx.body(t, forged)); !errors.Is(err, errBadSignature) {
		t.Errorf("forged: %v", err)
	}
	// A raw SES record (raw message delivery on) is not an SNS message.
	if err := fx.intake.Handle(t.Context(), []byte(sesRecord("Complaint", `,"complaint":{}`))); err == nil {
		t.Error("a raw record was accepted")
	}
	// Another topic's message is dropped without being checked or recorded.
	other := notification(sesRecord("Complaint", `,"complaint":{"timestamp":"2026-12-03T15:01:02.345Z"}`))
	other.TopicARN = "arn:aws:sns:ca-central-1:999999999999:someone-else"
	if err := fx.intake.Handle(t.Context(), fx.body(t, fx.sns.sign(t, other, "2"))); err != nil {
		t.Errorf("other topic: %v", err)
	}
	if len(fx.applied) != 0 || len(fx.sns.gets) != 1 {
		t.Errorf("applied %v; fetched %v", fx.applied, fx.sns.gets)
	}
}

func TestIntakeConfirmsOnlyItsOwnTopic(t *testing.T) {
	fx := newIntake(t)
	confirmation := func(topic, subscribe string) Envelope {
		return fx.sns.sign(t, Envelope{ //nolint:gosec // a fictional token
			Type: "SubscriptionConfirmation", MessageID: "5c1b2f6e-0000-4000-8000-000000000002", TopicARN: topic,
			Token: "2336412f37fb687f5d51e6e2425example", SubscribeURL: subscribe,
			Message:   "You have chosen to subscribe to the topic. To confirm the subscription, visit the SubscribeURL.",
			Timestamp: "2026-12-03T15:04:05.000Z",
		}, "2")
	}
	good := "https://sns.ca-central-1.amazonaws.com/?Action=ConfirmSubscription&TopicArn=" + testTopic + "&Token=2336412f"

	// Another topic: not confirmed.
	if err := fx.intake.Handle(t.Context(), fx.body(t, confirmation("arn:aws:sns:ca-central-1:999999999999:other", good))); err != nil {
		t.Fatal(err)
	}
	// Its own topic, but a link away from SNS: refused.
	if err := fx.intake.Handle(t.Context(), fx.body(t, confirmation(testTopic, "https://example.test/confirm"))); err == nil {
		t.Error("a link away from SNS was followed")
	}
	// Its own topic: confirmed.
	if err := fx.intake.Handle(t.Context(), fx.body(t, confirmation(testTopic, good))); err != nil {
		t.Fatal(err)
	}
	var confirmed []string
	for _, u := range fx.sns.gets {
		if u != testCertURL {
			confirmed = append(confirmed, u)
		}
	}
	if len(confirmed) != 1 || confirmed[0] != good {
		t.Errorf("followed %v", confirmed)
	}
}

func TestIntakeRun(t *testing.T) {
	fx := newIntake(t)
	q := &memQueue{messages: []string{
		string(fx.body(t, fx.sns.sign(t, notification(sesRecord("Bounce", `,"bounce":{"bounceType":"Permanent","timestamp":"2026-12-03T15:01:02.345Z"}`)), "2"))),
		"not from SNS",
		string(fx.body(t, fx.sns.sign(t, notification(sesRecord("Send", `,"send":{}`)), "2"))),
	}}
	fx.intake.Queue = q
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		fx.intake.Run(ctx)
	}()
	deadline := time.After(5 * time.Second)
	for {
		q.mu.Lock()
		n := q.receives
		q.mu.Unlock()
		if n >= 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the queue was not read")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	// The bounce and the send are done with; the stranger stays.
	if strings.Join(q.deleted, ",") != "handle-a,handle-c" {
		t.Errorf("deleted %v", q.deleted)
	}
	if len(fx.applied) != 1 || fx.applied[0].Kind != messaging.EventBounced {
		t.Errorf("applied %+v", fx.applied)
	}
}
