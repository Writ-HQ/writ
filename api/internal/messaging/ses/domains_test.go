package ses

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// fakeIdentities records the calls and answers with errs by operation.
type fakeIdentities struct {
	calls  []string
	create *sesv2.CreateEmailIdentityInput
	from   *sesv2.PutEmailIdentityMailFromAttributesInput
	set    *sesv2.PutEmailIdentityConfigurationSetAttributesInput
	get    *sesv2.GetEmailIdentityOutput
	errs   map[string]error
}

func (f *fakeIdentities) CreateEmailIdentity(_ context.Context, in *sesv2.CreateEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.CreateEmailIdentityOutput, error) {
	f.calls, f.create = append(f.calls, "create"), in
	if err := f.errs["create"]; err != nil {
		return nil, err
	}
	return &sesv2.CreateEmailIdentityOutput{DkimAttributes: &types.DkimAttributes{Tokens: []string{"t1", "t2", "t3"}}}, nil
}

func (f *fakeIdentities) PutEmailIdentityMailFromAttributes(_ context.Context, in *sesv2.PutEmailIdentityMailFromAttributesInput, _ ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityMailFromAttributesOutput, error) {
	f.calls, f.from = append(f.calls, "mail_from"), in
	return &sesv2.PutEmailIdentityMailFromAttributesOutput{}, f.errs["mail_from"]
}

func (f *fakeIdentities) PutEmailIdentityConfigurationSetAttributes(_ context.Context, in *sesv2.PutEmailIdentityConfigurationSetAttributesInput, _ ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityConfigurationSetAttributesOutput, error) {
	f.calls, f.set = append(f.calls, "configuration_set"), in
	return &sesv2.PutEmailIdentityConfigurationSetAttributesOutput{}, f.errs["configuration_set"]
}

func (f *fakeIdentities) GetEmailIdentity(_ context.Context, _ *sesv2.GetEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.GetEmailIdentityOutput, error) {
	f.calls = append(f.calls, "get")
	if err := f.errs["get"]; err != nil {
		return nil, err
	}
	return f.get, nil
}

func (f *fakeIdentities) DeleteEmailIdentity(_ context.Context, _ *sesv2.DeleteEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.DeleteEmailIdentityOutput, error) {
	f.calls = append(f.calls, "delete")
	return &sesv2.DeleteEmailIdentityOutput{}, f.errs["delete"]
}

func apiErr(code string) error {
	return &smithy.GenericAPIError{Code: code, Message: "about news@example.ca"}
}

func TestIdentitiesCreate(t *testing.T) {
	f := &fakeIdentities{}
	s := NewIdentities(f, "ca-central-1", "writ-staging", "staging")
	tenant := uuid.New()
	setup, err := s.Create(t.Context(), "example.ca", tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(setup.DkimTokens) != 3 || setup.MailFromMX != "feedback-smtp.ca-central-1.amazonses.com" {
		t.Errorf("setup = %+v", setup)
	}
	tags := map[string]string{}
	for _, tag := range f.create.Tags {
		tags[*tag.Key] = *tag.Value
	}
	if *f.create.EmailIdentity != "example.ca" || f.create.DkimSigningAttributes.NextSigningKeyLength != types.DkimSigningKeyLengthRsa2048Bit ||
		tags[TagEnvironment] != "staging" || tags[TagWorkspace] != tenant.String() || len(tags) != 2 {
		t.Errorf("create = %+v, tags %v", f.create, tags)
	}
	if *f.from.MailFromDomain != "bounce.example.ca" || f.from.BehaviorOnMxFailure != types.BehaviorOnMxFailureUseDefaultValue {
		t.Errorf("mail from = %+v", f.from)
	}
	if *f.set.ConfigurationSetName != "writ-staging" {
		t.Errorf("configuration set = %+v", f.set)
	}
}

func TestIdentitiesErrors(t *testing.T) {
	ctx := t.Context()
	for code, want := range map[string]error{"AlreadyExistsException": messaging.ErrIdentityExists, "BadRequestException": messaging.ErrIdentityRejected} {
		f := &fakeIdentities{errs: map[string]error{"create": apiErr(code)}}
		if _, err := NewIdentities(f, "ca-central-1", "c", "staging").Create(ctx, "example.ca", uuid.New()); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
		if len(f.calls) != 1 {
			t.Errorf("%s: then %q", code, f.calls)
		}
	}
	// Half made: deleted again, to be tried whole; SES's message, which
	// may name an address, is not kept.
	f := &fakeIdentities{errs: map[string]error{"configuration_set": apiErr("TooManyRequestsException")}}
	_, err := NewIdentities(f, "ca-central-1", "c", "staging").Create(ctx, "example.ca", uuid.New())
	if err == nil || errors.Is(err, messaging.ErrIdentityExists) || f.calls[len(f.calls)-1] != "delete" {
		t.Errorf("half made: %v, %q", err, f.calls)
	}
	if err != nil && (strings.Contains(err.Error(), "news@") || !strings.Contains(err.Error(), "TooManyRequestsException")) {
		t.Errorf("error = %v", err)
	}

	f = &fakeIdentities{errs: map[string]error{"get": apiErr("NotFoundException"), "delete": apiErr("NotFoundException")}}
	s := NewIdentities(f, "ca-central-1", "c", "staging")
	if _, err := s.Get(ctx, "example.ca"); !errors.Is(err, messaging.ErrIdentityMissing) {
		t.Errorf("get missing: %v", err)
	}
	if err := s.Delete(ctx, "example.ca"); err != nil {
		t.Errorf("deleting one gone: %v", err)
	}
	f.errs["delete"] = apiErr("AccessDeniedException")
	if err := s.Delete(ctx, "example.ca"); err == nil {
		t.Error("a refused delete passed")
	}
}

func TestIdentitiesGet(t *testing.T) {
	f := &fakeIdentities{get: &sesv2.GetEmailIdentityOutput{
		DkimAttributes:     &types.DkimAttributes{Status: types.DkimStatusTemporaryFailure},
		MailFromAttributes: &types.MailFromAttributes{MailFromDomainStatus: types.MailFromDomainStatusSuccess},
	}}
	got, err := NewIdentities(f, "ca-central-1", "c", "staging").Get(t.Context(), "example.ca")
	if err != nil || got.DkimStatus != "temporary_failure" || got.MailFromStatus != "success" {
		t.Errorf("get = %+v, %v", got, err)
	}
}
