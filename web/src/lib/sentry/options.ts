import { scrubEvent } from "./scrub";

// The settings every Sentry.init in the web app uses: errors only, nothing
// personal (docs/decisions/0040-error-reporting.md). Kept free of the SDK's
// imports so that a test can check them and the SDK loads only when a DSN
// is set.

export type SentrySettings = {
  dsn: string;
  environment?: string;
  release?: string;
};

/** readSentrySettings returns the settings for a DSN, or null when reporting is off. */
export function readSentrySettings(
  dsn: string | undefined,
  environment: string | undefined,
  release: string | undefined,
): SentrySettings | null {
  const value = dsn?.trim();
  if (!value) return null;
  return {
    dsn: value,
    environment: environment?.trim() || "production",
    release: release?.trim() || undefined,
  };
}

/** sentryOptions are the options for Sentry.init: no tracing, replay, profiling, PII or breadcrumbs. */
export function sentryOptions(settings: SentrySettings) {
  return {
    dsn: settings.dsn,
    environment: settings.environment,
    release: settings.release,
    sendDefaultPii: false,
    tracesSampleRate: 0,
    // Only errors: no logs, and no local variables on the server.
    enableLogs: false,
    includeLocalVariables: false,
    beforeBreadcrumb: () => null,
    beforeSend: <T extends object>(event: T) => scrubEvent(event),
    beforeSendTransaction: () => null,
  };
}
