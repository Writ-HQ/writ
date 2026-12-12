import type { Instrumentation } from "next";

import { reportSettings, sendErrorReport } from "@/lib/errors/report";
import { readSentrySettings, sentryOptions } from "@/lib/sentry/options";

// Error reporting on the server (docs/decisions/0040-error-reporting.md):
// on only with SENTRY_DSN, and the SDK is loaded only then. Writ's own
// error tracking (decision 0079) gets each error too, with API_URL and
// ERROR_REPORT_KEY.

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
// proxy. Each Sentry event passes through scrubEvent; Writ's own report
// holds no message or request to begin with.
export const onRequestError: Instrumentation.onRequestError = async (...args) => {
  const [error, , context] = args;
  await sendErrorReport(error, context, reportSettings(process.env));
  if (!settings()) return;
  const Sentry = await import("@sentry/nextjs");
  Sentry.captureRequestError(...args);
};
