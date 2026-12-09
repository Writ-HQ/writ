import type { Instrumentation } from "next";

import { readSentrySettings, sentryOptions } from "@/lib/sentry/options";

// Error reporting on the server (docs/decisions/0040-error-reporting.md):
// on only with SENTRY_DSN, and the SDK is loaded only then.

function settings() {
  return readSentrySettings(
    process.env.SENTRY_DSN,
    process.env.SENTRY_ENVIRONMENT || process.env.ENVIRONMENT,
    process.env.NEXT_PUBLIC_SENTRY_RELEASE,
  );
}

export async function register() {
  const s = settings();
  if (!s) return;
  const Sentry = await import("@sentry/nextjs");
  Sentry.init(sentryOptions(s));
}

// Errors in server components, route handlers, server actions and the
// proxy. Each event passes through scrubEvent.
export const onRequestError: Instrumentation.onRequestError = async (...args) => {
  if (!settings()) return;
  const Sentry = await import("@sentry/nextjs");
  Sentry.captureRequestError(...args);
};
