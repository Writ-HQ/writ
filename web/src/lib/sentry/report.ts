// reportError sends an error caught by an error page in the browser to the
// error tracker, when it is on (docs/decisions/0040-error-reporting.md).
// Errors thrown while rendering on the server are reported there instead,
// by onRequestError in src/instrumentation.ts.
export function reportError(error: unknown): void {
  if (!process.env.NEXT_PUBLIC_SENTRY_DSN) return;
  void import("@sentry/nextjs").then((Sentry) => Sentry.captureException(error));
}
