package ses

import (
	"context"
	"errors"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// IdentityAPI is the part of the SES v2 client that workspaces' sending
// domains use (decision 0091).
type IdentityAPI interface {
	CreateEmailIdentity(ctx context.Context, in *sesv2.CreateEmailIdentityInput, optFns ...func(*sesv2.Options)) (*sesv2.CreateEmailIdentityOutput, error)
	PutEmailIdentityMailFromAttributes(ctx context.Context, in *sesv2.PutEmailIdentityMailFromAttributesInput, optFns ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityMailFromAttributesOutput, error)
	PutEmailIdentityConfigurationSetAttributes(ctx context.Context, in *sesv2.PutEmailIdentityConfigurationSetAttributesInput, optFns ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityConfigurationSetAttributesOutput, error)
	GetEmailIdentity(ctx context.Context, in *sesv2.GetEmailIdentityInput, optFns ...func(*sesv2.Options)) (*sesv2.GetEmailIdentityOutput, error)
	DeleteEmailIdentity(ctx context.Context, in *sesv2.DeleteEmailIdentityInput, optFns ...func(*sesv2.Options)) (*sesv2.DeleteEmailIdentityOutput, error)
}

// The tags on every identity Writ makes for a workspace. The worker's
// role may touch only identities tagged with its own environment, so
// staging cannot reach production's identities, nor Writ's own domains,
// which carry no such tag.
const (
	TagEnvironment = "writ-environment"
	TagWorkspace   = "writ-workspace"
)

// Identities makes, reads and deletes workspaces' domain identities in
// SES: Easy DKIM (RSA 2048), a custom MAIL FROM domain under
// messaging.MailFromLabel, and the environment's configuration set, so
// that their bounces and complaints come back as Writ's own do.
type Identities struct {
	client           IdentityAPI
	region           string
	configurationSet string
	environment      string
}

// NewIdentities returns the SES identities for one environment.
func NewIdentities(client IdentityAPI, region, configurationSet, environment string) *Identities {
	return &Identities{client: client, region: region, configurationSet: configurationSet, environment: environment}
}

var _ messaging.Identities = (*Identities)(nil)

// Create makes the identity, then sets its MAIL FROM domain and
// configuration set. An identity SES has already, whoever made it, is
// messaging.ErrIdentityExists, and Writ leaves it alone.
func (s *Identities) Create(ctx context.Context, domain string, tenantID uuid.UUID) (messaging.IdentitySetup, error) {
	out, err := s.client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
		EmailIdentity: aws.String(domain),
		DkimSigningAttributes: &types.DkimSigningAttributes{
			NextSigningKeyLength: types.DkimSigningKeyLengthRsa2048Bit,
		},
		Tags: []types.Tag{
			{Key: aws.String(TagEnvironment), Value: aws.String(s.environment)},
			{Key: aws.String(TagWorkspace), Value: aws.String(tenantID.String())},
		},
	})
	if err != nil {
		switch code(err) {
		case "AlreadyExistsException":
			return messaging.IdentitySetup{}, messaging.ErrIdentityExists
		case "BadRequestException":
			return messaging.IdentitySetup{}, messaging.ErrIdentityRejected
		}
		return messaging.IdentitySetup{}, identityErr("creating", err)
	}
	if _, err := s.client.PutEmailIdentityMailFromAttributes(ctx, &sesv2.PutEmailIdentityMailFromAttributesInput{
		EmailIdentity:       aws.String(domain),
		MailFromDomain:      aws.String(messaging.MailFromLabel + "." + domain),
		BehaviorOnMxFailure: types.BehaviorOnMxFailureUseDefaultValue,
	}); err != nil {
		return messaging.IdentitySetup{}, s.undo(ctx, domain, identityErr("setting the MAIL FROM domain of", err))
	}
	if _, err := s.client.PutEmailIdentityConfigurationSetAttributes(ctx, &sesv2.PutEmailIdentityConfigurationSetAttributesInput{
		EmailIdentity:        aws.String(domain),
		ConfigurationSetName: aws.String(s.configurationSet),
	}); err != nil {
		return messaging.IdentitySetup{}, s.undo(ctx, domain, identityErr("setting the configuration set of", err))
	}
	var tokens []string
	if out.DkimAttributes != nil {
		tokens = out.DkimAttributes.Tokens
	}
	return messaging.IdentitySetup{DkimTokens: tokens, MailFromMX: "feedback-smtp." + s.region + ".amazonses.com"}, nil
}

// undo deletes an identity half made, so that trying again can make it
// whole; the job is tried again with err.
func (s *Identities) undo(ctx context.Context, domain string, err error) error {
	if delErr := s.Delete(ctx, domain); delErr != nil {
		return errors.Join(err, delErr)
	}
	return err
}

// Get reads the DKIM and MAIL FROM statuses.
func (s *Identities) Get(ctx context.Context, domain string) (messaging.IdentityState, error) {
	out, err := s.client.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(domain)})
	if err != nil {
		if code(err) == "NotFoundException" {
			return messaging.IdentityState{}, messaging.ErrIdentityMissing
		}
		return messaging.IdentityState{}, identityErr("reading", err)
	}
	var state messaging.IdentityState
	if out.DkimAttributes != nil {
		state.DkimStatus = strings.ToLower(string(out.DkimAttributes.Status))
	}
	if out.MailFromAttributes != nil {
		state.MailFromStatus = strings.ToLower(string(out.MailFromAttributes.MailFromDomainStatus))
	}
	return state, nil
}

// Delete deletes the identity; one already gone is fine.
func (s *Identities) Delete(ctx context.Context, domain string) error {
	_, err := s.client.DeleteEmailIdentity(ctx, &sesv2.DeleteEmailIdentityInput{EmailIdentity: aws.String(domain)})
	if err != nil && code(err) != "NotFoundException" {
		return identityErr("deleting", err)
	}
	return nil
}

func code(err error) string {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode()
	}
	return ""
}

// identityErr keeps SES's error code only, as Send does.
func identityErr(what string, err error) error {
	if c := code(err); c != "" {
		return errors.New("ses: " + what + " a domain identity: " + c)
	}
	return errors.New("ses: " + what + " a domain identity: " + err.Error())
}
