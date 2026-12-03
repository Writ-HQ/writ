package ses

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfig(t *testing.T) {
	if _, on, err := LoadConfig(env(nil)); on || err != nil {
		t.Errorf("nothing set: on %v, %v", on, err)
	}
	full := map[string]string{
		"SES_CONFIGURATION_SET": "writ-staging",
		"SES_EVENTS_TOPIC_ARN":  "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events",
		"SES_EVENTS_QUEUE_URL":  "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events",
	}
	cfg, on, err := LoadConfig(env(full))
	if err != nil || !on || cfg.Region != "ca-central-1" || cfg.ConfigurationSet != "writ-staging" {
		t.Errorf("full: %+v, %v, %v", cfg, on, err)
	}

	for name, tc := range map[string]struct {
		change map[string]string
		want   string
	}{
		"half made":       {map[string]string{"SES_CONFIGURATION_SET": ""}, "SES_CONFIGURATION_SET"},
		"US region":       {map[string]string{"SES_REGION": "us-east-1"}, "SES_REGION"},
		"no topic":        {map[string]string{"SES_EVENTS_TOPIC_ARN": ""}, "SES_EVENTS_TOPIC_ARN"},
		"topic in US":     {map[string]string{"SES_EVENTS_TOPIC_ARN": "arn:aws:sns:us-east-1:123456789012:t"}, "SES_EVENTS_TOPIC_ARN"},
		"other region":    {map[string]string{"SES_REGION": "ca-west-1"}, "SES_EVENTS_TOPIC_ARN"},
		"no queue":        {map[string]string{"SES_EVENTS_QUEUE_URL": ""}, "SES_EVENTS_QUEUE_URL"},
		"queue not SQS":   {map[string]string{"SES_EVENTS_QUEUE_URL": "https://example.test/123456789012/q"}, "SES_EVENTS_QUEUE_URL"},
		"bad set name":    {map[string]string{"SES_CONFIGURATION_SET": "writ staging"}, "SES_CONFIGURATION_SET"},
		"queue over http": {map[string]string{"SES_EVENTS_QUEUE_URL": "http://sqs.ca-central-1.amazonaws.com/123456789012/q"}, "SES_EVENTS_QUEUE_URL"},
	} {
		m := map[string]string{}
		for k, v := range full {
			m[k] = v
		}
		for k, v := range tc.change {
			m[k] = v
		}
		if _, _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v does not name %s", name, err, tc.want)
		}
	}
}
