// Package ses sends Writ's email through Amazon SES (API v2) and reads
// what SES reports about it, its bounces and complaints, from an SQS
// queue that SES's SNS topic feeds (decision 0028). It is the provider
// behind messaging.Sender; nothing outside the worker uses it.
package ses

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/smithy-go"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// SendAPI is the part of the SES v2 client the sender uses.
type SendAPI interface {
	SendEmail(ctx context.Context, in *sesv2.SendEmailInput, optFns ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

// Sender sends each message as a raw MIME message, the same bytes the
// file stand-in writes (messaging.Email.Bytes): From with the tenant's
// name, Reply-To, the one-click unsubscribe headers, and both parts in
// UTF-8. Its tags name the tenant, mailing and recipient, and the
// configuration set publishes what happens to it.
type Sender struct {
	client           SendAPI
	configurationSet string
}

// NewSender returns a sender that uses client and, for every message, the
// configuration set (which may be "" only in tests).
func NewSender(client SendAPI, configurationSet string) *Sender {
	return &Sender{client: client, configurationSet: configurationSet}
}

// tagPattern is what SES accepts as a tag's name or value.
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// Send hands the message to SES and returns SES's message id. A message
// SES refuses for good is messaging.ErrRejected; anything else, throttling
// included, may pass, and the job tries again later.
func (s *Sender) Send(ctx context.Context, e messaging.Email) (string, error) {
	raw, err := e.Bytes(time.Now())
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(e.Tags))
	for name := range e.Tags {
		names = append(names, name)
	}
	sort.Strings(names)
	tags := make([]types.MessageTag, 0, len(names))
	for _, name := range names {
		value := e.Tags[name]
		if !tagPattern.MatchString(name) || !tagPattern.MatchString(value) {
			// Tags are Writ's own ids; this is a programming error.
			return "", fmt.Errorf("ses: the tag %q is not one SES accepts", name)
		}
		tags = append(tags, types.MessageTag{Name: aws.String(name), Value: aws.String(value)})
	}
	in := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(e.From),
		Destination:      &types.Destination{ToAddresses: []string{e.To}},
		Content:          &types.EmailContent{Raw: &types.RawMessage{Data: raw}},
		EmailTags:        tags,
	}
	if s.configurationSet != "" {
		in.ConfigurationSetName = aws.String(s.configurationSet)
	}
	out, err := s.client.SendEmail(ctx, in)
	if err != nil {
		return "", classify(err)
	}
	if out == nil || aws.ToString(out.MessageId) == "" {
		return "", errors.New("ses: SES returned no message id")
	}
	return aws.ToString(out.MessageId), nil
}

// classify turns what SES said into what the sending job distinguishes.
// Only the error's code is kept: SES's messages can name the recipient's
// address, and the error is logged and stored with the job.
//
// MessageRejected and BadRequestException are about this message (its
// content or its address), so it is never sent: messaging.ErrRejected.
// Everything else is about the account or the service, not the message:
// throttling, sending paused, a domain or configuration set not (yet)
// verified or found, the account suspended, a server error, the network.
// Those may pass, and marking every recipient failed would lose the
// mailing, so the job waits and tries again.
func classify(err error) error {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		// The network or a cancelled context: no word from SES, and
		// nothing personal in the error.
		return fmt.Errorf("ses: sending: %w", err)
	}
	code := apiErr.ErrorCode()
	var rejected *types.MessageRejected
	var bad *types.BadRequestException
	if errors.As(err, &rejected) || errors.As(err, &bad) {
		return fmt.Errorf("%w (SES: %s)", messaging.ErrRejected, code)
	}
	return fmt.Errorf("ses: sending: SES said %s; will try again", code)
}
