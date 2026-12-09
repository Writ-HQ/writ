import { readSentrySettings, sentryOptions } from "@/lib/sentry/options";

// Error reporting in the browser (docs/decisions/0040-error-reporting.md):
// on only when NEXT_PUBLIC_SENTRY_DSN was set at build time, and the SDK is
// loaded only then. Errors only: no tracing, replay or breadcrumbs.

const settings = readSentrySettings(
  process.env.NEXT_PUBLIC_SENTRY_DSN,
  process.env.NEXT_PUBLIC_SENTRY_ENVIRONMENT,
  process.env.NEXT_PUBLIC_SENTRY_RELEASE,
);

// Integrations that record what people do or where they go.
const excluded = new Set(["BrowserTracing", "Replay", "ReplayCanvas", "Feedback", "Breadcrumbs", "BrowserSession"]);

if (settings) {
  void import("@sentry/nextjs").then((Sentry) => {
    Sentry.init({
      ...sentryOptions(settings),
      integrations: (defaults) => defaults.filter((integration) => !excluded.has(integration.name)),
    });
  });
}
