package ses

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// fakeSES stands in for SES's SendEmail operation and keeps what it was
// sent.
type fakeSES struct {
	mu       sync.Mutex
	requests []sendRequest
	paths    []string
	auth     []string
	// fail, if set, is the status and error type to answer with.
	status    int
	errorType string
}

type sendRequest struct {
	ConfigurationSetName string
	FromEmailAddress     string
	Destination          struct{ ToAddresses []string }
	Content              struct{ Raw struct{ Data string } }
	EmailTags            []struct{ Name, Value string }
}

func (f *fakeSES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req sendRequest
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	status, errorType := f.status, f.errorType
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.Header().Set("X-Amzn-ErrorType", errorType)
		w.WriteHeader(status)
		// SES's messages can name the address; it must not survive.
		_, _ = w.Write([]byte(`{"message":"Email address is not verified: alex@example.test"}`))
		return
	}
	_, _ = w.Write([]byte(`{"MessageId":"0100018c-example-message-id"}`))
}

func newTestSender(t *testing.T, f *fakeSES) *Sender {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	client := sesv2.New(sesv2.Options{
		Region:           DefaultRegion,
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "fictional-secret", ""),
		RetryMaxAttempts: 1,
	})
	return NewSender(client, "writ-staging")
}

func testEmail() messaging.Email {
	return messaging.Email{
		From: "mail@example.test", FromName: "Bureau de la députée Example", ReplyTo: "office@example.test",
		To: "alex@example.test", Subject: "Assemblée publique à Trois-Rivières",
		Text: "Bonjour à tous, l'assemblée aura lieu à l'école.", HTML: "<p>Bonjour à tous</p>",
		Unsubscribe: "https://api.example.test/v1/unsubscribe?token=abc",
		Tags: map[string]string{
			"tenant": "8f0b8c1e-6c1c-4d2a-9a51-0d6f3b3f1a11", "mailing": "2b1d0c84-5d43-4a52-8a4e-9f0e6c1c7b22",
			"recipient": "c3f9e0a1-7b2d-4e8f-9c3a-1d2e3f4a5b33",
		},
	}
}

func TestSendRawMessage(t *testing.T) {
	f := &fakeSES{}
	s := newTestSender(t, f)
	id, err := s.Send(t.Context(), testEmail())
	if err != nil {
		t.Fatal(err)
	}
	if id != "0100018c-example-message-id" {
		t.Errorf("id = %q", id)
	}
	if len(f.requests) != 1 || f.paths[0] != "POST /v2/email/outbound-emails" {
		t.Fatalf("requests = %v", f.paths)
	}
	if !strings.Contains(f.auth[0], "/ca-central-1/ses/aws4_request") {
		t.Errorf("not signed for SES in ca-central-1: %q", f.auth[0])
	}
	req := f.requests[0]
	if req.ConfigurationSetName != "writ-staging" || req.FromEmailAddress != "mail@example.test" ||
		len(req.Destination.ToAddresses) != 1 || req.Destination.ToAddresses[0] != "alex@example.test" {
		t.Errorf("request = %+v", req)
	}
	tags := map[string]string{}
	for _, tag := range req.EmailTags {
		tags[tag.Name] = tag.Value
	}
	if len(tags) != 3 || tags["recipient"] != testEmail().Tags["recipient"] || tags["tenant"] != testEmail().Tags["tenant"] {
		t.Errorf("tags = %v", req.EmailTags)
	}

	raw, err := base64.StdEncoding.DecodeString(req.Content.Raw.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		if len(line) > 998 {
			t.Fatalf("a line is %d characters", len(line))
		}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	h := msg.Header
	dec := new(mime.WordDecoder)
	if subject, err := dec.DecodeHeader(h.Get("Subject")); err != nil || subject != "Assemblée publique à Trois-Rivières" {
		t.Errorf("subject = %q (%v)", subject, err)
	}
	from, err := h.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "Bureau de la députée Example" || from[0].Address != "mail@example.test" {
		t.Errorf("from = %v (%v)", from, err)
	}
	if h.Get("Reply-To") != "<office@example.test>" || h.Get("To") != "<alex@example.test>" {
		t.Errorf("reply-to %q, to %q", h.Get("Reply-To"), h.Get("To"))
	}
	if h.Get("List-Unsubscribe") != "<https://api.example.test/v1/unsubscribe?token=abc>" ||
		h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" {
		t.Errorf("unsubscribe headers = %q, %q", h.Get("List-Unsubscribe"), h.Get("List-Unsubscribe-Post"))
	}
	_, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for _, want := range []struct{ kind, body string }{{"text/plain", testEmail().Text}, {"text/html", testEmail().HTML}} {
		p, err := parts.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil || p.Header.Get("Content-Type") != want.kind+"; charset=utf-8" || string(body) != want.body {
			t.Errorf("part %q = %q (%v)", p.Header.Get("Content-Type"), body, err)
		}
	}
}

func TestSendErrors(t *testing.T) {
	for _, tc := range []struct {
		status    int
		errorType string
		rejected  bool
	}{
		{http.StatusBadRequest, "MessageRejected", true},
		{http.StatusBadRequest, "BadRequestException", true},
		{http.StatusTooManyRequests, "TooManyRequestsException", false},
		{http.StatusBadRequest, "LimitExceededException", false},
		{http.StatusBadRequest, "SendingPausedException", false},
		{http.StatusBadRequest, "MailFromDomainNotVerifiedException", false},
		{http.StatusBadRequest, "AccountSuspendedException", false},
		{http.StatusNotFound, "NotFoundException", false},
		{http.StatusInternalServerError, "InternalFailure", false},
		{http.StatusServiceUnavailable, "ServiceUnavailable", false},
	} {
		t.Run(tc.errorType, func(t *testing.T) {
			s := newTestSender(t, &fakeSES{status: tc.status, errorType: tc.errorType})
			_, err := s.Send(t.Context(), testEmail())
			if err == nil {
				t.Fatal("no error")
			}
			if errors.Is(err, messaging.ErrRejected) != tc.rejected {
				t.Errorf("error %v: rejected = %v, want %v", err, !tc.rejected, tc.rejected)
			}
			if strings.Contains(err.Error(), "alex@") {
				t.Errorf("the error names the address: %v", err)
			}
			if !strings.Contains(err.Error(), tc.errorType) {
				t.Errorf("the error does not name SES's code: %v", err)
			}
		})
	}
}

// Throttling is retried by the SDK first; when it persists, the job is
// told to try again later.
func TestSendThrottledIsRetriedThenTemporary(t *testing.T) {
	f := &fakeSES{status: http.StatusTooManyRequests, errorType: "TooManyRequestsException"}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	client := sesv2.New(sesv2.Options{
		Region: DefaultRegion, BaseEndpoint: aws.String(srv.URL),
		Credentials:      credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "fictional-secret", ""),
		RetryMaxAttempts: 2,
	})
	_, err := NewSender(client, "").Send(t.Context(), testEmail())
	if err == nil || errors.Is(err, messaging.ErrRejected) {
		t.Fatalf("error = %v, want a temporary one", err)
	}
	if len(f.requests) != 2 {
		t.Errorf("SES was asked %d times, want 2", len(f.requests))
	}
	if f.requests[0].ConfigurationSetName != "" {
		t.Errorf("configuration set = %q", f.requests[0].ConfigurationSetName)
	}
}

// A message the file stand-in would refuse is refused before SES sees it.
func TestSendRefusesBadMessages(t *testing.T) {
	f := &fakeSES{}
	s := newTestSender(t, f)
	e := testEmail()
	e.To = "not an address"
	if _, err := s.Send(t.Context(), e); !errors.Is(err, messaging.ErrRejected) {
		t.Errorf("bad address: %v", err)
	}
	e = testEmail()
	e.Subject = "Hi\r\nBcc: someone@example.test"
	if _, err := s.Send(t.Context(), e); err == nil {
		t.Error("a header with a line break was sent")
	}
	e = testEmail()
	e.Tags = map[string]string{"tenant": "not ok!"}
	if _, err := s.Send(t.Context(), e); err == nil {
		t.Error("a bad tag was sent")
	}
	if len(f.requests) != 0 {
		t.Errorf("SES was asked %d times", len(f.requests))
	}
}
