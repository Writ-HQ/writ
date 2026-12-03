package ses

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// sesEvent is the part of an SES event-publishing record Writ reads
// ("Contents of event data that Amazon SES publishes to Amazon SNS"). The
// addresses in it are never read.
type sesEvent struct {
	EventType string `json:"eventType"`
	Mail      struct {
		Tags map[string][]string `json:"tags"`
	} `json:"mail"`
	Bounce *struct {
		BounceType string `json:"bounceType"`
		Timestamp  string `json:"timestamp"`
	} `json:"bounce"`
	Complaint *struct {
		ComplaintSubType *string `json:"complaintSubType"`
		Timestamp        string  `json:"timestamp"`
	} `json:"complaint"`
	Delivery *stamped `json:"delivery"`
	Open     *stamped `json:"open"`
	Click    *stamped `json:"click"`
}

type stamped struct {
	Timestamp string `json:"timestamp"`
}

// ParseEvent turns one SES event record into what messaging.ApplyEvents
// records. ok is false for an event Writ does not record (a send, a
// delay, a test message with no recipient tag, a complaint SES made up
// from its own suppression list) and for one that is not SES's.
func ParseEvent(raw []byte) (e messaging.Event, ok bool) {
	var r sesEvent
	if err := json.Unmarshal(raw, &r); err != nil {
		return messaging.Event{}, false
	}
	tenant, err1 := uuid.Parse(first(r.Mail.Tags["tenant"]))
	recipient, err2 := uuid.Parse(first(r.Mail.Tags["recipient"]))
	if err1 != nil || err2 != nil {
		return messaging.Event{}, false
	}
	e = messaging.Event{TenantID: tenant, RecipientID: recipient}
	switch {
	case r.EventType == "Bounce" && r.Bounce != nil:
		e.Kind, e.At = messaging.EventBounced, stamp(r.Bounce.Timestamp)
		// Only a permanent bounce stops mail to the address; SES reports
		// a transient one only after it has given up retrying, and the
		// address may work another day.
		e.Permanent = r.Bounce.BounceType == "Permanent"
	case r.EventType == "Complaint" && r.Complaint != nil:
		// A complaint marked as from the account's (or an SES tenant's)
		// suppression list is not a complaint about this message: SES
		// did not send it, because of something in another tenant,
		// perhaps. It must not withdraw consent here.
		if r.Complaint.ComplaintSubType != nil && *r.Complaint.ComplaintSubType != "" {
			return messaging.Event{}, false
		}
		e.Kind, e.At = messaging.EventComplained, stamp(r.Complaint.Timestamp)
	case r.EventType == "Delivery" && r.Delivery != nil:
		e.Kind, e.At = messaging.EventDelivered, stamp(r.Delivery.Timestamp)
	case r.EventType == "Open" && r.Open != nil:
		e.Kind, e.At = messaging.EventOpened, stamp(r.Open.Timestamp)
	case r.EventType == "Click" && r.Click != nil:
		e.Kind, e.At = messaging.EventClicked, stamp(r.Click.Timestamp)
	default:
		return messaging.Event{}, false
	}
	return e, true
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// stamp reads an event's time; a time it cannot read is the zero time,
// which ApplyEvents takes as now.
func stamp(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// QueueAPI is the part of the SQS client the intake uses.
type QueueAPI interface {
	ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, optFns ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, optFns ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// Intake reads SES's events from the SQS queue that SES's SNS topic
// feeds, checks each was signed by SNS for the expected topic, and records
// them with Apply (messaging.ApplyEvents). A message is deleted from the
// queue once it is recorded or known to be of no use. One that fails
// verification, or could not be recorded, stays: SQS offers it again
// later, and after a few tries moves it to the dead-letter queue for a
// person to look at.
type Intake struct {
	Queue    QueueAPI
	QueueURL string
	TopicARN string
	Verifier *Verifier
	Apply    func(ctx context.Context, events []messaging.Event) error
	Logger   *slog.Logger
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
			in.Logger.Warn("ses events: reading the queue failed", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			continue
		}
		for _, m := range out.Messages {
			if err := in.Handle(ctx, []byte(aws.ToString(m.Body))); err != nil {
				in.Logger.Warn("ses events: a message was not recorded; it stays in the queue",
					"sqs_message_id", aws.ToString(m.MessageId), "error", err)
				continue
			}
			if _, err := in.Queue.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl: aws.String(in.QueueURL), ReceiptHandle: m.ReceiptHandle,
			}); err != nil && ctx.Err() == nil {
				// It is offered again and recorded again, which changes
				// nothing: the first event of each kind is kept.
				in.Logger.Warn("ses events: deleting a message failed", "error", err)
			}
		}
	}
}

// Handle deals with one message from the queue. nil means it may be
// deleted.
func (in *Intake) Handle(ctx context.Context, body []byte) error {
	var e Envelope
	if err := json.Unmarshal(body, &e); err != nil || e.Type == "" {
		return errors.New("ses events: the message is not from SNS (is raw message delivery on?)")
	}
	if e.TopicARN != in.TopicARN {
		// Not ours, whoever sent it: dropped, unverified.
		in.Logger.Warn("ses events: a message from another topic was dropped", "sns_message_id", e.MessageID)
		return nil
	}
	if err := in.Verifier.Verify(ctx, e); err != nil {
		return err
	}
	switch e.Type {
	case typeSubscriptionConfirmation:
		if err := in.Verifier.confirm(ctx, e); err != nil {
			return err
		}
		in.Logger.Info("ses events: subscription to the topic confirmed")
		return nil
	case typeUnsubscribeConfirmation:
		in.Logger.Warn("ses events: the queue was unsubscribed from the topic; bounces and complaints no longer arrive")
		return nil
	}
	event, ok := ParseEvent([]byte(e.Message))
	if !ok {
		return nil
	}
	if err := in.Apply(ctx, []messaging.Event{event}); err != nil {
		return fmt.Errorf("ses events: recording: %w", err)
	}
	in.Logger.Info("ses event recorded", "kind", string(event.Kind), "permanent", event.Permanent,
		"tenant_id", event.TenantID, "sns_message_id", e.MessageID)
	return nil
}
