package ses

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// DefaultRegion is where Writ's email is sent from: data stays in Canada.
const DefaultRegion = "ca-central-1"

// Config is how a worker reaches SES, from the environment. SES is used
// when SES_CONFIGURATION_SET is set; the configuration set is what
// publishes bounces and complaints, so there is no SES without it.
type Config struct {
	// Region is SES's region (SES_REGION, default ca-central-1). Only
	// Canadian regions are accepted.
	Region string
	// ConfigurationSet names the SES configuration set every message is
	// sent with (SES_CONFIGURATION_SET). Its event destination is the
	// SNS topic below.
	ConfigurationSet string
	// TopicARN is the SNS topic SES publishes events to
	// (SES_EVENTS_TOPIC_ARN); messages from any other topic are dropped.
	TopicARN string
	// QueueURL is the SQS queue subscribed to that topic, which the
	// worker reads (SES_EVENTS_QUEUE_URL).
	QueueURL string
}

var (
	regionPattern   = regexp.MustCompile(`^ca-[a-z]+-[0-9]$`)
	configSetName   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	topicARNPattern = regexp.MustCompile(`^arn:aws:sns:(ca-[a-z]+-[0-9]):[0-9]{12}:[A-Za-z0-9_-]{1,256}$`)
)

// LoadConfig reads the SES settings with getenv. on is false when
// SES_CONFIGURATION_SET is not set; any other SES setting then is an
// error, so a half-made setup is noticed.
func LoadConfig(getenv func(string) string) (cfg Config, on bool, err error) {
	cfg = Config{
		Region:           strings.TrimSpace(getenv("SES_REGION")),
		ConfigurationSet: strings.TrimSpace(getenv("SES_CONFIGURATION_SET")),
		TopicARN:         strings.TrimSpace(getenv("SES_EVENTS_TOPIC_ARN")),
		QueueURL:         strings.TrimSpace(getenv("SES_EVENTS_QUEUE_URL")),
	}
	if cfg.ConfigurationSet == "" {
		if cfg.Region != "" || cfg.TopicARN != "" || cfg.QueueURL != "" {
			return Config{}, false, errors.New("SES_CONFIGURATION_SET: is required with the other SES_ settings")
		}
		return Config{}, false, nil
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}
	var errs []error
	if !regionPattern.MatchString(cfg.Region) {
		errs = append(errs, fmt.Errorf("SES_REGION: %q is not a Canadian AWS region such as ca-central-1", cfg.Region))
	}
	if !configSetName.MatchString(cfg.ConfigurationSet) {
		errs = append(errs, fmt.Errorf("SES_CONFIGURATION_SET: %q is not a configuration set name", cfg.ConfigurationSet))
	}
	if m := topicARNPattern.FindStringSubmatch(cfg.TopicARN); m == nil {
		errs = append(errs, errors.New("SES_EVENTS_TOPIC_ARN: is required: the ARN of the SNS topic SES publishes bounces and complaints to"))
	} else if m[1] != cfg.Region {
		errs = append(errs, fmt.Errorf("SES_EVENTS_TOPIC_ARN: is in %s, not in SES_REGION %s", m[1], cfg.Region))
	}
	if u, err := url.Parse(cfg.QueueURL); err != nil || u.Scheme != "https" || u.Host != "sqs."+cfg.Region+".amazonaws.com" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Count(strings.Trim(u.Path, "/"), "/") != 1 {
		errs = append(errs, fmt.Errorf("SES_EVENTS_QUEUE_URL: is required: the URL of the SQS queue the topic feeds, such as https://sqs.%s.amazonaws.com/123456789012/writ-ses-events", cfg.Region))
	}
	if len(errs) > 0 {
		return Config{}, false, errors.Join(errs...)
	}
	return cfg, true, nil
}

// Clients makes the SES and SQS clients for cfg. Credentials come from
// the standard AWS chain: the task role in ECS, a profile or environment
// variables on a developer's machine. Writ keeps no AWS keys of its own.
func Clients(ctx context.Context, cfg Config) (*sesv2.Client, *sqs.Client, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(cfg.Region))
	if err != nil {
		return nil, nil, fmt.Errorf("ses: loading the AWS configuration: %w", err)
	}
	return sesv2.NewFromConfig(awsCfg), sqs.NewFromConfig(awsCfg), nil
}
