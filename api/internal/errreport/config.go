package errreport

import (
	"runtime/debug"
	"strings"
)

// Config is where and how events are sent.
type Config struct {
	// DSN is the project's Sentry DSN (SENTRY_DSN). Empty turns reporting
	// off. Any host that speaks Sentry's protocol works: sentry.io,
	// self-hosted Sentry or GlitchTip. Choosing it is a decision for a
	// person (docs/before-launch.md).
	DSN string
	// Environment is staging, production or local (SENTRY_ENVIRONMENT).
	Environment string
	// Release is the git commit the binary was built from, or "".
	Release string
	// Service names what is reporting: api or worker. It is sent as the
	// server name, in place of the host's.
	Service string
}

// release is set at build time with
// -ldflags "-X github.com/Writ-HQ/writ/api/internal/errreport.release=<commit>"
// (the Dockerfile's GIT_COMMIT).
var release string

// LoadConfig reads SENTRY_DSN and SENTRY_ENVIRONMENT. Without
// SENTRY_ENVIRONMENT the environment is fallbackEnv: the API passes its
// ENVIRONMENT setting.
func LoadConfig(getenv func(string) string, service, fallbackEnv string) Config {
	env := strings.TrimSpace(getenv("SENTRY_ENVIRONMENT"))
	if env == "" {
		env = fallbackEnv
	}
	return Config{
		DSN:         strings.TrimSpace(getenv("SENTRY_DSN")),
		Environment: env,
		Release:     Release(),
		Service:     service,
	}
}

// Release is the commit the binary was built from: the one stamped by
// the build, or else the one Go recorded from git, or "".
func Release() string {
	if release != "" {
		return release
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}
