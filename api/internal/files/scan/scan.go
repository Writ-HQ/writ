// Package scan reads the malware scan's results for files in the bucket
// (decision 0036): Amazon GuardDuty Malware Protection for S3 scans each
// new object, EventBridge sends each result to an SQS queue, and the
// worker reads it here and records it with Record.
//
// The events name a bucket and a key, never anything in the file. Keys
// are ids (package files), so they can be logged.
package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// Verdict is what a scan found.
type Verdict string

// The verdicts.
const (
	// Clean: no threats found.
	Clean Verdict = "clean"
	// Infected: threats found.
	Infected Verdict = "infected"
	// Failed: the file could not be scanned (unsupported, access denied,
	// failed or skipped). It stays closed.
	Failed Verdict = "failed"
)

// Result is one file's scan result.
type Result struct {
	Key     string
	Verdict Verdict
}

// The EventBridge event GuardDuty sends ("Monitoring S3 object scans with
// Amazon EventBridge"), the parts Writ reads.
const (
	eventSource     = "aws.guardduty"
	eventDetailType = "GuardDuty Malware Protection Object Scan Result"
)

type event struct {
	Source     string `json:"source"`
	DetailType string `json:"detail-type"`
	Detail     struct {
		ScanStatus      string `json:"scanStatus"`
		ResourceType    string `json:"resourceType"`
		S3ObjectDetails struct {
			BucketName string `json:"bucketName"`
			ObjectKey  string `json:"objectKey"`
		} `json:"s3ObjectDetails"`
		ScanResultDetails struct {
			ScanResultStatus string `json:"scanResultStatus"`
		} `json:"scanResultDetails"`
	} `json:"detail"`
}

// Parse reads one message from the queue: a GuardDuty scan result for an
// object in bucket. ok is false for anything else.
func Parse(body []byte, bucket string) (r Result, ok bool) {
	var e event
	if err := json.Unmarshal(body, &e); err != nil {
		return Result{}, false
	}
	d := e.Detail
	if e.Source != eventSource || e.DetailType != eventDetailType ||
		d.S3ObjectDetails.BucketName != bucket || d.S3ObjectDetails.ObjectKey == "" {
		return Result{}, false
	}
	r = Result{Key: d.S3ObjectDetails.ObjectKey, Verdict: Failed}
	if d.ScanStatus == "COMPLETED" {
		switch d.ScanResultDetails.ScanResultStatus {
		case "NO_THREATS_FOUND":
			r.Verdict = Clean
		case "THREATS_FOUND":
			r.Verdict = Infected
		}
	}
	return r, true
}

// QueueAPI is the part of the SQS client the intake uses.
type QueueAPI interface {
	ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, optFns ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, optFns ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// NewQueue returns an SQS client for region, with credentials from the
// AWS chain.
func NewQueue(ctx context.Context, region string) (*sqs.Client, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("scan: loading the AWS configuration: %w", err)
	}
	return sqs.NewFromConfig(awsCfg), nil
}

// Intake reads scan results from the queue and records them. A message is
// deleted once it is recorded or known to be of no use; one that could
// not be recorded stays, and SQS offers it again, then moves it to the
// dead-letter queue for a person to look at.
type Intake struct {
	Queue    QueueAPI
	QueueURL string
	// Bucket is the files bucket: results for any other are dropped.
	Bucket string
	Record func(ctx context.Context, r Result) error
	Logger *slog.Logger
	// Wait is how long to pause after the queue cannot be read (default
	// five seconds).
	Wait time.Duration
}

// Run reads the queue until ctx is cancelled.
func (in *Intake) Run(ctx context.Context) {
	wait := in.Wait
	if wait <= 0 {
		wait = 5 * time.Second
	}
	for ctx.Err() == nil {
		out, err := in.Queue.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:            aws.String(in.QueueURL),
			MaxNumberOfMessages: 10,
			WaitTimeSeconds:     20,
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			in.Logger.Warn("scan results: reading the queue failed", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			continue
		}
		for _, m := range out.Messages {
			if err := in.Handle(ctx, []byte(aws.ToString(m.Body))); err != nil {
				in.Logger.Warn("scan results: a message was not recorded; it stays in the queue",
					"sqs_message_id", aws.ToString(m.MessageId), "error", err)
				continue
			}
			if _, err := in.Queue.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl: aws.String(in.QueueURL), ReceiptHandle: m.ReceiptHandle,
			}); err != nil && ctx.Err() == nil {
				// It is offered again and recorded again, which changes
				// nothing: only a file waiting for its scan is updated.
				in.Logger.Warn("scan results: deleting a message failed", "error", err)
			}
		}
	}
}

// Handle deals with one message from the queue. nil means it may be
// deleted.
func (in *Intake) Handle(ctx context.Context, body []byte) error {
	r, ok := Parse(body, in.Bucket)
	if !ok {
		in.Logger.Warn("scan results: a message that is not a scan result for the bucket was dropped")
		return nil
	}
	if err := in.Record(ctx, r); err != nil {
		return fmt.Errorf("scan results: recording: %w", err)
	}
	level := slog.LevelInfo
	if r.Verdict != Clean {
		level = slog.LevelWarn
	}
	in.Logger.Log(ctx, level, "scan result recorded", "verdict", string(r.Verdict), "key", r.Key)
	return nil
}

// QueueURLFromEnv reads SCAN_RESULTS_QUEUE_URL. It is required with a
// bucket (bucketOn), since without it no document would ever open, and
// refused without one.
func QueueURLFromEnv(getenv func(string) string, bucketOn bool) (string, error) {
	url := strings.TrimSpace(getenv("SCAN_RESULTS_QUEUE_URL"))
	switch {
	case bucketOn && url == "":
		return "", errors.New("SCAN_RESULTS_QUEUE_URL: is required with FILES_BUCKET (the malware scan's results, decision 0036)")
	case !bucketOn && url != "":
		return "", errors.New("SCAN_RESULTS_QUEUE_URL: is set without FILES_BUCKET")
	case url != "" && !strings.HasPrefix(url, "https://sqs."):
		return "", errors.New("SCAN_RESULTS_QUEUE_URL: is not an SQS queue URL")
	}
	return url, nil
}
