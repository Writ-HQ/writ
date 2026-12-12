import type { components } from "@/lib/api/schema.gen";

// Writ's own error tracking for the web app's server (decision 0080): an
// error in a server component, route handler, server action or the proxy
// is sent to the API, which keeps it with the API's and the worker's. Only
// the error's type, the kind of request, the route's pattern and the
// stack's functions and lines are sent: never the message, the request or
// who made it. Browser errors are not sent here.

type ErrorReport = components["schemas"]["ErrorReport"];
type Frame = components["schemas"]["ErrorFrame"];
type Kind = ErrorReport["kind"];

const MAX_FRAMES = 50;
const MAX_TEXT = 300;
const KEY_MIN = 32;
const TIMEOUT_MS = 3000;

const clip = (s: string, n: number) => [...s].slice(0, n).join("");

/** The error's class, such as TypeError: never its message. */
export function errorType(error: unknown): string {
  if (error instanceof Error) {
    const name = error.constructor?.name && error.constructor.name !== "Object" ? error.constructor.name : error.name;
    return clip(name || "Error", 200);
  }
  if (error === null) return "null";
  return typeof error;
}

/**
 * Where in the code, from a V8 stack ("    at fn (file:line:col)"),
 * outermost first and at most the innermost 50. The first line, which
 * holds the message, and anything else that is not a frame are left out.
 * Files are cut to the part after the build folder, and their query
 * strings dropped.
 */
export function parseStack(stack: string | undefined): Frame[] {
  if (!stack) return [];
  const frames: Frame[] = [];
  for (const raw of stack.split("\n")) {
    const line = raw.trim();
    if (!line.startsWith("at ")) continue;
    const body = line.slice(3).replace(/^async /, "");
    const paren = /^(.*?) \((.*)\)$/.exec(body);
    const fn = paren?.[1] ?? "";
    const where = paren?.[2] ?? body;
    const loc = /^(.*?):(\d+)(?::\d+)?$/.exec(where);
    const file = loc?.[1] ?? where;
    const lineNo = loc?.[2] ? Number(loc[2]) : 0;
    frames.push({
      function: clip(fn, MAX_TEXT),
      file: clip(shortFile(file), MAX_TEXT),
      line: Number.isSafeInteger(lineNo) && lineNo <= 10_000_000 ? lineNo : 0,
      in_app: !file.includes("node_modules") && !file.startsWith("node:") && file !== "<anonymous>" && file !== "native",
    });
  }
  // V8 lists the innermost first.
  return frames.reverse().slice(-MAX_FRAMES);
}

function shortFile(file: string): string {
  let f = file.replace(/[?#].*$/, "").replace(/^file:\/\//, "").replace(/^webpack-internal:\/\/\/(\([^)]*\)\/)?/, "");
  for (const marker of ["/.next/", "/node_modules/", "/src/"]) {
    const at = f.lastIndexOf(marker);
    if (at >= 0) {
      f = f.slice(at + 1);
      break;
    }
  }
  return f;
}

/** The kind of request, as Next.js names it; the proxy was once middleware. */
export function requestKind(routeType: string): Kind | null {
  switch (routeType) {
    case "render":
    case "route":
    case "action":
    case "proxy":
      return routeType;
    case "middleware":
      return "proxy";
    default:
      return null;
  }
}

/** The report for an error, from what onRequestError is given. */
export function errorReport(error: unknown, context: { routePath?: string; routeType?: string }, release?: string): ErrorReport | null {
  const kind = requestKind(context.routeType ?? "");
  if (!kind) return null;
  const report: ErrorReport = {
    type: errorType(error),
    kind,
    route: clip(context.routePath ?? "", 300),
    frames: parseStack(error instanceof Error ? error.stack : undefined),
  };
  if (release) report.release = clip(release, 100);
  return report;
}

type Settings = { apiUrl: string; key: string; release?: string };

/** The settings to report with, or null when API_URL or a long enough ERROR_REPORT_KEY is missing. */
export function reportSettings(env: Record<string, string | undefined>): Settings | null {
  const apiUrl = env.API_URL?.trim();
  const key = env.ERROR_REPORT_KEY?.trim();
  if (!apiUrl || !key || key.length < KEY_MIN) return null;
  return { apiUrl: apiUrl.replace(/\/+$/, ""), key, release: env.NEXT_PUBLIC_SENTRY_RELEASE?.trim() || undefined };
}

/**
 * Sends the report, waiting at most three seconds. Never throws: a report
 * that cannot be sent is dropped, as reporting must not break a page.
 */
export async function sendErrorReport(
  error: unknown,
  context: { routePath?: string; routeType?: string },
  settings: Settings | null,
  fetcher: typeof fetch = fetch,
): Promise<void> {
  if (!settings) return;
  try {
    const report = errorReport(error, context, settings.release);
    if (!report) return;
    await fetcher(`${settings.apiUrl}/v1/error-reports`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Writ-Error-Report-Key": settings.key },
      body: JSON.stringify(report),
      signal: AbortSignal.timeout(TIMEOUT_MS),
      cache: "no-store",
    });
  } catch {
    // Dropped: see above.
  }
}
