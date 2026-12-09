// Error reporting (docs/decisions/0040-error-reporting.md): what an event
// may carry. Every event passes through scrubEvent before it leaves the
// browser or the server, whatever the SDK put in it.
//
// Nothing personal is sent: no request body, cookies, query string or
// fragment (unsubscribe, sign-up and invitation tokens travel in them),
// no header but User-Agent and Content-Type, no server action arguments
// or other extra data, no breadcrumbs, no local variables, no user but an
// opaque Writ ID, and no exception messages, which can quote what someone
// typed. An exception keeps its type and its stack.

// The shapes scrubEvent reads, kept loose so that it does not depend on the
// SDK's types (and works on any version's events).
type Frame = { filename?: string; abs_path?: string; vars?: unknown; [key: string]: unknown };
type ExceptionValue = {
  type?: string;
  value?: string;
  stacktrace?: { frames?: Frame[] };
  [key: string]: unknown;
};

export type ScrubbableEvent = {
  message?: unknown;
  logentry?: unknown;
  transaction?: string;
  request?: {
    url?: string;
    method?: string;
    headers?: Record<string, string>;
    [key: string]: unknown;
  };
  user?: Record<string, unknown>;
  breadcrumbs?: unknown;
  extra?: unknown;
  contexts?: Record<string, unknown>;
  tags?: Record<string, unknown>;
  exception?: { values?: ExceptionValue[] };
  threads?: unknown;
  [key: string]: unknown;
};

const allowedHeaders = new Set(["user-agent", "content-type"]);
const allowedContexts = new Set(["os", "runtime", "browser", "device"]);
const allowedTags = new Set(["request_id", "route", "status", "tenant_id", "runtime"]);
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** stripUrl removes a URL's query string and fragment. */
export function stripUrl(url: string): string {
  const cut = url.search(/[?#]/);
  return cut === -1 ? url : url.slice(0, cut);
}

/**
 * scrubEvent is the SDK's beforeSend: it returns the event without anything
 * that could be personal. It takes any event object, read as a
 * ScrubbableEvent, so that the SDK's own event types fit.
 */
export function scrubEvent<T extends object>(input: T): T {
  const event = input as ScrubbableEvent;
  if (event.request) {
    const headers: Record<string, string> = {};
    for (const [name, value] of Object.entries(event.request.headers ?? {})) {
      if (allowedHeaders.has(name.toLowerCase())) headers[name] = value;
    }
    event.request = {
      ...(event.request.url ? { url: stripUrl(event.request.url) } : {}),
      ...(event.request.method ? { method: event.request.method } : {}),
      headers,
    };
  }

  const id = event.user?.id;
  if (typeof id === "string" && uuid.test(id)) {
    event.user = { id };
  } else {
    delete event.user;
  }

  delete event.breadcrumbs;
  delete event.extra;
  delete event.message;
  delete event.logentry;
  delete event.threads;
  if (event.transaction) event.transaction = stripUrl(event.transaction);

  if (event.contexts) {
    for (const key of Object.keys(event.contexts)) {
      if (!allowedContexts.has(key)) delete event.contexts[key];
    }
  }
  if (event.tags) {
    for (const [key, value] of Object.entries(event.tags)) {
      const bad = !allowedTags.has(key) || (key === "tenant_id" && !(typeof value === "string" && uuid.test(value)));
      if (bad) delete event.tags[key];
      else if (typeof value === "string") event.tags[key] = stripUrl(value);
    }
  }

  for (const exception of event.exception?.values ?? []) {
    delete exception.value;
    for (const frame of exception.stacktrace?.frames ?? []) {
      delete frame.vars;
      if (frame.filename) frame.filename = stripUrl(frame.filename);
      if (frame.abs_path) frame.abs_path = stripUrl(frame.abs_path);
    }
  }
  return input;
}
