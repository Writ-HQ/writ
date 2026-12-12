import { CONSENT_EVENT, errorReportsAllowed } from "@/lib/consent";
import { readSentrySettings, sentryOptions } from "@/lib/sentry/options";

// Error reporting in the browser (docs/decisions/0040-error-reporting.md):
// on only when NEXT_PUBLIC_SENTRY_DSN was set at build time, and the SDK is
// loaded only then. Errors only: no tracing, replay or breadcrumbs. On the
// public website it also waits for the visitor's "Accept all" in the cookie
// box (decision 0072); in the signed-in app it is part of the service.

const settings = readSentrySettings(
  process.env.NEXT_PUBLIC_SENTRY_DSN,
  process.env.NEXT_PUBLIC_SENTRY_ENVIRONMENT,
  process.env.NEXT_PUBLIC_SENTRY_RELEASE,
);

// Integrations that record what people do or where they go.
const excluded = new Set(["BrowserTracing", "Replay", "ReplayCanvas", "Feedback", "Breadcrumbs", "BrowserSession"]);

let started = false;

function start() {
  if (!settings || started || !errorReportsAllowed(window.location.pathname, document.cookie)) return;
  started = true;
  void import("@sentry/nextjs").then((Sentry) => {
    Sentry.init({
      ...sentryOptions(settings),
      integrations: (defaults) => defaults.filter((integration) => !excluded.has(integration.name)),
    });
  });
}

// A visitor who changes their mind in "Cookie settings" stops reports at once.
function changed() {
  if (started && !errorReportsAllowed(window.location.pathname, document.cookie)) {
    started = false;
    void import("@sentry/nextjs").then((Sentry) => Sentry.close());
    return;
  }
  start();
}

if (settings) {
  start();
  window.addEventListener(CONSENT_EVENT, changed);
}
