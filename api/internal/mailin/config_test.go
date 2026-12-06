package mailin

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfig(t *testing.T) {
	ses := map[string]string{
		"INBOUND_DOMAIN":    "Cases.Example.ca",
		"INBOUND_QUEUE_URL": "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-inbound",
		"INBOUND_TOPIC_ARN": "arn:aws:sns:ca-central-1:123456789012:writ-inbound",
		"INBOUND_BUCKET":    "writ-staging-inbound",
	}
	cfg, err := LoadConfig(env(ses), true)
	if err != nil || !cfg.SES() || cfg.Domain != "cases.example.ca" {
		t.Fatalf("SES: %+v %v", cfg, err)
	}
	cfg, err = LoadConfig(env(map[string]string{"INBOUND_DOMAIN": "cases.example.ca", "INBOUND_DIR": "/tmp/in"}), true)
	if err != nil || cfg.SES() || cfg.Dir != "/tmp/in" {
		t.Fatalf("folder: %+v %v", cfg, err)
	}
	cfg, err = LoadConfig(env(map[string]string{"INBOUND_DOMAIN": "cases.example.ca"}), false)
	if err != nil || cfg.Domain != "cases.example.ca" {
		t.Fatalf("API: %+v %v", cfg, err)
	}
	if cfg, err = LoadConfig(env(nil), true); err != nil || cfg.Domain != "" {
		t.Fatalf("off: %+v %v", cfg, err)
	}

	withDir := map[string]string{"INBOUND_DIR": "/tmp/in"}
	for k, v := range ses {
		withDir[k] = v
	}
	for name, tc := range map[string]struct {
		env    map[string]string
		intake bool
		want   string
	}{
		"no domain":       {map[string]string{"INBOUND_DIR": "/tmp/in"}, true, "INBOUND_DOMAIN: is required"},
		"bad domain":      {map[string]string{"INBOUND_DOMAIN": "not a domain", "INBOUND_DIR": "x"}, true, "is not a domain"},
		"worker, nowhere": {map[string]string{"INBOUND_DOMAIN": "cases.example.ca"}, true, "needs where mail arrives"},
		"both":            {withDir, true, "set one"},
		"API with intake": {ses, false, "the API needs only INBOUND_DOMAIN"},
		"half of SES":     {map[string]string{"INBOUND_DOMAIN": "cases.example.ca", "INBOUND_BUCKET": "writ-inbound"}, true, "INBOUND_QUEUE_URL: is required"},
		"other region":    {map[string]string{"INBOUND_DOMAIN": "cases.example.ca", "INBOUND_BUCKET": "writ-inbound", "INBOUND_QUEUE_URL": "https://sqs.us-east-1.amazonaws.com/123456789012/q", "INBOUND_TOPIC_ARN": "arn:aws:sns:us-east-1:123456789012:t"}, true, "INBOUND_TOPIC_ARN"},
	} {
		_, err := LoadConfig(env(tc.env), tc.intake)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}
