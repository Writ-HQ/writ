package mailin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// Region is where SES receives Writ's mail: data stays in Canada.
const Region = "ca-central-1"

// Config is where forwarded email arrives, from the environment.
type Config struct {
	// Domain is the domain the forwarding addresses are at
	// (INBOUND_DOMAIN). "" means this server receives no email.
	Domain string
	// Dir is a folder of .eml files standing in for SES in development
	// (INBOUND_DIR).
	Dir string
	// QueueURL, TopicARN and Bucket are SES's: the SQS queue the worker
	// reads (INBOUND_QUEUE_URL), the SNS topic SES tells
	// (INBOUND_TOPIC_ARN), and the bucket SES writes each message to
	// (INBOUND_BUCKET).
	QueueURL, TopicARN, Bucket string
}

// SES is whether mail comes from SES rather than a folder.
func (c Config) SES() bool { return c.QueueURL != "" }

var (
	domainPattern   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	topicARNPattern = regexp.MustCompile(`^arn:aws:sns:` + Region + `:[0-9]{12}:[A-Za-z0-9_-]{1,256}$`)
	bucketPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// LoadConfig reads the settings with getenv. intake is whether this
// process takes mail in (the worker): it then needs exactly one of SES's
// three settings or INBOUND_DIR. The API needs only the domain, and any
// of the others there is an error. Without INBOUND_DOMAIN everything else
// must be unset, so a half-made setup is noticed.
func LoadConfig(getenv func(string) string, intake bool) (Config, error) {
	cfg := Config{
		Domain:   strings.ToLower(strings.TrimSpace(getenv("INBOUND_DOMAIN"))),
		Dir:      strings.TrimSpace(getenv("INBOUND_DIR")),
		QueueURL: strings.TrimSpace(getenv("INBOUND_QUEUE_URL")),
		TopicARN: strings.TrimSpace(getenv("INBOUND_TOPIC_ARN")),
		Bucket:   strings.TrimSpace(getenv("INBOUND_BUCKET")),
	}
	others := cfg.Dir != "" || cfg.QueueURL != "" || cfg.TopicARN != "" || cfg.Bucket != ""
	switch {
	case cfg.Domain == "" && others:
		return Config{}, errors.New("INBOUND_DOMAIN: is required with the other INBOUND_ settings")
	case cfg.Domain == "":
		return Config{}, nil
	case !domainPattern.MatchString(cfg.Domain):
		return Config{}, fmt.Errorf("INBOUND_DOMAIN: %q is not a domain such as cases.example.ca", cfg.Domain)
	case !intake && others:
		return Config{}, errors.New("INBOUND_DIR, INBOUND_QUEUE_URL, INBOUND_TOPIC_ARN, INBOUND_BUCKET: are the worker's; the API needs only INBOUND_DOMAIN")
	case !intake:
		return cfg, nil
	}
	ses := cfg.QueueURL != "" || cfg.TopicARN != "" || cfg.Bucket != ""
	switch {
	case ses && cfg.Dir != "":
		return Config{}, errors.New("INBOUND_DIR and INBOUND_QUEUE_URL: set one; INBOUND_DIR (a folder) is for development only")
	case !ses && cfg.Dir == "":
		return Config{}, errors.New("INBOUND_DOMAIN: needs where mail arrives: INBOUND_QUEUE_URL, INBOUND_TOPIC_ARN and INBOUND_BUCKET (Amazon SES) or INBOUND_DIR (a folder, development only)")
	case !ses:
		return cfg, nil
	}
	var errs []error
	if u, err := url.Parse(cfg.QueueURL); err != nil || u.Scheme != "https" || u.Host != "sqs."+Region+".amazonaws.com" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Count(strings.Trim(u.Path, "/"), "/") != 1 {
		errs = append(errs, fmt.Errorf("INBOUND_QUEUE_URL: is required: the URL of the SQS queue the topic feeds, such as https://sqs.%s.amazonaws.com/123456789012/writ-inbound", Region))
	}
	if !topicARNPattern.MatchString(cfg.TopicARN) {
		errs = append(errs, fmt.Errorf("INBOUND_TOPIC_ARN: is required: the ARN of the SNS topic SES tells of each message, in %s", Region))
	}
	if !bucketPattern.MatchString(cfg.Bucket) {
		errs = append(errs, errors.New("INBOUND_BUCKET: is required: the bucket SES writes received messages to"))
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

// Clients makes the SQS and S3 clients for SES's intake, with credentials
// from the AWS chain.
func Clients(ctx context.Context) (*sqs.Client, *s3.Client, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(Region))
	if err != nil {
		return nil, nil, fmt.Errorf("mailin: loading the AWS configuration: %w", err)
	}
	return sqs.NewFromConfig(awsCfg), s3.NewFromConfig(awsCfg), nil
}
