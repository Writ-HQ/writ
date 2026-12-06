package mailin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/Writ-HQ/writ/api/internal/messaging/ses"
)

// Verdicts are what the provider found when the message arrived: PASS,
// FAIL, GRAY or PROCESSING_FAILED for each check.
type Verdicts struct {
	SPF, DKIM, DMARC, Virus string
}

// Trusted is whether Writ takes the message: DMARC passed, and the virus
// scan passed. SPF and DKIM alone are not enough: either can pass for a
// domain other than the From address's, which only DMARC ties them to
// (decision 0037).
func (v Verdicts) Trusted() bool {
	pass := func(s string) bool { return strings.EqualFold(s, "PASS") }
	return pass(v.DMARC) && pass(v.Virus)
}

// Inbound is a message as it arrived.
type Inbound struct {
	// Recipients are the addresses it was delivered to.
	Recipients []string
	Raw        []byte
	Verdicts   Verdicts
}

// Receive deals with one message. nil means it is done with; an error
// means it should be offered again.
type Receive func(ctx context.Context, in Inbound) error

// QueueAPI is the part of the SQS client the intake uses.
type QueueAPI interface {
	ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, optFns ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, optFns ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// ObjectAPI is the part of the S3 client the intake uses.
type ObjectAPI interface {
	GetObject(ctx context.Context, in *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	DeleteObject(ctx context.Context, in *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
}

// SESIntake takes mail SES received: a receipt rule writes each message
// to the inbound bucket and tells an SNS topic, which feeds an SQS queue.
// Each notification is checked to be signed by SNS for the expected
// topic; the message is read from the bucket, handed to Receive, and
// deleted from the bucket. A message that could not be handled stays in
// the queue: SQS offers it again, then moves it to the dead-letter queue.
type SESIntake struct {
	Queue    QueueAPI
	QueueURL string
	TopicARN string
	Verifier *ses.Verifier
	Objects  ObjectAPI
	// Bucket is the inbound bucket: notifications for any other are
	// dropped.
	Bucket  string
	Receive Receive
	Logger  *slog.Logger
	// Wait is how long to pause after the queue cannot be read (default
	// five seconds).
	Wait time.Duration
}

// Run reads the queue until ctx is cancelled.
func (in *SESIntake) Run(ctx context.Context) {
	wait := in.Wait
	if wait <= 0 {
		wait = 5 * time.Second
	}
	for ctx.Err() == nil {
		out, err := in.Queue.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl: aws.String(in.QueueURL), MaxNumberOfMessages: 10, WaitTimeSeconds: 20,
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			in.Logger.Warn("case email: reading the queue failed", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			continue
		}
		for _, m := range out.Messages {
			if err := in.Handle(ctx, []byte(aws.ToString(m.Body))); err != nil {
				in.Logger.Warn("case email: a message was not handled; it stays in the queue",
					"sqs_message_id", aws.ToString(m.MessageId), "error", err)
				continue
			}
			if _, err := in.Queue.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl: aws.String(in.QueueURL), ReceiptHandle: m.ReceiptHandle,
			}); err != nil && ctx.Err() == nil {
				// It is offered again; the bucket no longer has the
				// message, so it is dropped then.
				in.Logger.Warn("case email: deleting a message failed", "error", err)
			}
		}
	}
}

// notification is SES's receipt notification ("Contents of notifications
// for Amazon SES email receiving"), the parts Writ reads.
type notification struct {
	NotificationType string `json:"notificationType"`
	Receipt          struct {
		Recipients   []string `json:"recipients"`
		SPFVerdict   verdict  `json:"spfVerdict"`
		DKIMVerdict  verdict  `json:"dkimVerdict"`
		DMARCVerdict verdict  `json:"dmarcVerdict"`
		VirusVerdict verdict  `json:"virusVerdict"`
		Action       struct {
			Type       string `json:"type"`
			BucketName string `json:"bucketName"`
			ObjectKey  string `json:"objectKey"`
		} `json:"action"`
	} `json:"receipt"`
}

type verdict struct {
	Status string `json:"status"`
}

// Handle deals with one message from the queue. nil means it may be
// deleted.
func (in *SESIntake) Handle(ctx context.Context, body []byte) error {
	var e ses.Envelope
	if err := json.Unmarshal(body, &e); err != nil || e.Type == "" {
		return errors.New("case email: the message is not from SNS (is raw message delivery on?)")
	}
	if e.TopicARN != in.TopicARN {
		in.Logger.Warn("case email: a message from another topic was dropped", "sns_message_id", e.MessageID)
		return nil
	}
	if err := in.Verifier.Verify(ctx, e); err != nil {
		return err
	}
	switch e.Type {
	case "SubscriptionConfirmation":
		if err := in.Verifier.Confirm(ctx, e); err != nil {
			return err
		}
		in.Logger.Info("case email: subscription to the topic confirmed")
		return nil
	case "UnsubscribeConfirmation":
		in.Logger.Warn("case email: the queue was unsubscribed from the topic; forwarded email no longer arrives")
		return nil
	}
	var n notification
	if err := json.Unmarshal([]byte(e.Message), &n); err != nil || n.NotificationType != "Received" {
		in.Logger.Warn("case email: a notification that is not a received message was dropped", "sns_message_id", e.MessageID)
		return nil
	}
	a := n.Receipt.Action
	if a.Type != "S3" || a.BucketName != in.Bucket || a.ObjectKey == "" {
		in.Logger.Warn("case email: a notification for another bucket was dropped", "sns_message_id", e.MessageID)
		return nil
	}
	raw, err := in.read(ctx, a.ObjectKey)
	if errors.Is(err, errGone) {
		// Handled already, or expired: nothing left to do.
		return nil
	}
	if err != nil {
		return err
	}
	if err := in.Receive(ctx, Inbound{
		Recipients: n.Receipt.Recipients, Raw: raw,
		Verdicts: Verdicts{
			SPF: n.Receipt.SPFVerdict.Status, DKIM: n.Receipt.DKIMVerdict.Status,
			DMARC: n.Receipt.DMARCVerdict.Status, Virus: n.Receipt.VirusVerdict.Status,
		},
	}); err != nil {
		return err
	}
	if _, err := in.Objects.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(in.Bucket), Key: aws.String(a.ObjectKey)}); err != nil {
		// The bucket's one-day expiry removes it.
		in.Logger.Warn("case email: deleting the received message failed", "error", err)
	}
	return nil
}

var errGone = errors.New("mailin: the message is no longer in the bucket")

// read reads a received message, at most one byte past MaxMessageBytes, so
// Parse can tell it is too large without reading all of it.
func (in *SESIntake) read(ctx context.Context, key string) ([]byte, error) {
	out, err := in.Objects.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(in.Bucket), Key: aws.String(key)})
	if err != nil {
		var missing interface{ ErrorCode() string }
		if errors.As(err, &missing) && missing.ErrorCode() == "NoSuchKey" {
			return nil, errGone
		}
		return nil, fmt.Errorf("case email: reading the received message: %w", err)
	}
	defer func() { _ = out.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(out.Body, MaxMessageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("case email: reading the received message: %w", err)
	}
	return raw, nil
}

// DirIntake stands in for SES in development: it takes .eml files from a
// folder, sent to the addresses in their To, Cc and Delivered-To headers,
// with every check passed. A file is deleted once handled; one that could
// not be is tried again at the next look.
type DirIntake struct {
	Dir     string
	Receive Receive
	Logger  *slog.Logger
	// Every is how often to look (default five seconds).
	Every time.Duration
}

// Run looks in the folder until ctx is cancelled.
func (in *DirIntake) Run(ctx context.Context) {
	every := in.Every
	if every <= 0 {
		every = 5 * time.Second
	}
	for {
		in.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// Once handles the .eml files in the folder now.
func (in *DirIntake) Once(ctx context.Context) {
	names, err := filepath.Glob(filepath.Join(in.Dir, "*.eml"))
	if err != nil {
		in.Logger.Warn("case email: reading the folder failed", "error", err)
		return
	}
	sort.Strings(names)
	for _, name := range names {
		if ctx.Err() != nil {
			return
		}
		if err := in.handle(ctx, name); err != nil {
			in.Logger.Warn("case email: a file was not handled; it stays", "file", filepath.Base(name), "error", err)
			continue
		}
		if err := os.Remove(name); err != nil {
			in.Logger.Warn("case email: deleting a handled file failed", "file", filepath.Base(name), "error", err)
		}
	}
}

func (in *DirIntake) handle(ctx context.Context, name string) error {
	f, err := os.Open(name) //nolint:gosec // a file in the operator's own folder
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxMessageBytes+1))
	_ = f.Close()
	if err != nil {
		return err
	}
	return in.Receive(ctx, Inbound{
		Recipients: recipientsOf(raw), Raw: raw,
		Verdicts: Verdicts{SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "PASS"},
	})
}

func recipientsOf(raw []byte) []string {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	var out []string
	for _, h := range []string{"Delivered-To", "To", "Cc"} {
		list, err := m.Header.AddressList(h)
		if err != nil {
			continue
		}
		for _, a := range list {
			out = append(out, a.Address)
		}
	}
	return out
}
