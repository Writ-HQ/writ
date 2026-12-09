import { describe, expect, it } from "vitest";

import { readSentrySettings, sentryOptions } from "./options";
import { scrubEvent, stripUrl, type ScrubbableEvent } from "./scrub";

// Fictional values that must never leave the browser or the server.
const email = "jane.doe@example.ca";
const token = "tok_9f8e7d6c5b4a";
const cookie = "writ-session=c0ok1eVa1ue";
const tenant = "6f1f8d2a-1b2c-4d3e-8f90-a1b2c3d4e5f6";
const user = "0b9e3c1d-2a4f-4b6c-9d8e-7f6a5b4c3d2e";
const forbidden = [email, token, "c0ok1eVa1ue", "12 Elm St", "203.0.113.9", "fragment-secret", "Jane"];

function dirtyEvent(): ScrubbableEvent {
  return {
    message: `could not save ${email}`,
    logentry: { message: email },
    transaction: `/en/unsubscribe?token=${token}`,
    request: {
      url: `https://app.example.ca/en/unsubscribe?token=${token}#fragment-secret`,
      method: "POST",
      data: { email, note: "lives at 12 Elm St" },
      query_string: `token=${token}`,
      cookies: { "writ-session": "c0ok1eVa1ue" },
      headers: { "User-Agent": "Vitest", Cookie: cookie, "X-Forwarded-For": "203.0.113.9", "content-type": "text/plain" },
    },
    user: { id: user, email, username: "Jane", ip_address: "203.0.113.9" },
    breadcrumbs: [{ message: `typed ${email}` }],
    extra: { args: [email] },
    contexts: { os: { name: "macOS" }, state: { form: email } },
    tags: { tenant_id: tenant, route: `/v1/people?q=${email}`, search: email, request_id: "req-1" },
    exception: {
      values: [
        {
          type: "TypeError",
          value: `Cannot read ${email}`,
          stacktrace: {
            frames: [{ filename: `https://app.example.ca/_next/x.js?token=${token}`, vars: { email } }],
          },
        },
      ],
    },
    threads: [{ name: email }],
  };
}

describe("scrubEvent", () => {
  it("removes everything that could be personal", () => {
    const out = JSON.stringify(scrubEvent(dirtyEvent()));
    for (const value of forbidden) expect(out).not.toContain(value);
  });

  it("keeps what helps find the fault", () => {
    const event = scrubEvent(dirtyEvent());
    expect(event.request).toEqual({
      url: "https://app.example.ca/en/unsubscribe",
      method: "POST",
      headers: { "User-Agent": "Vitest", "content-type": "text/plain" },
    });
    expect(event.user).toEqual({ id: user });
    expect(event.tags).toEqual({ tenant_id: tenant, route: "/v1/people", request_id: "req-1" });
    expect(event.contexts).toEqual({ os: { name: "macOS" } });
    expect(event.transaction).toBe("/en/unsubscribe");
    expect(event.exception?.values?.[0]?.type).toBe("TypeError");
    expect(event.exception?.values?.[0]?.value).toBeUndefined();
    expect(event.exception?.values?.[0]?.stacktrace?.frames?.[0]).toEqual({ filename: "https://app.example.ca/_next/x.js" });
  });

  it("drops a user and a tenant that are not Writ's UUIDs", () => {
    const event = scrubEvent({ user: { id: email }, tags: { tenant_id: "acme" } });
    expect(event.user).toBeUndefined();
    expect(event.tags).toEqual({});
  });
});

describe("stripUrl", () => {
  it("cuts the query string and the fragment", () => {
    expect(stripUrl("/a?b=c#d")).toBe("/a");
    expect(stripUrl("/a#d?b")).toBe("/a");
    expect(stripUrl("/a")).toBe("/a");
  });
});

describe("readSentrySettings", () => {
  it("is off without a DSN", () => {
    expect(readSentrySettings(undefined, "staging", "abc")).toBeNull();
    expect(readSentrySettings("  ", "staging", "abc")).toBeNull();
  });

  it("defaults the environment to production and drops an empty release", () => {
    expect(readSentrySettings("https://key@errors.example.invalid/1", "", " ")).toEqual({
      dsn: "https://key@errors.example.invalid/1",
      environment: "production",
      release: undefined,
    });
  });
});

describe("sentryOptions", () => {
  const options = sentryOptions({ dsn: "https://key@errors.example.invalid/1", environment: "staging" });

  it("sends errors only, with nothing personal", () => {
    expect(options.sendDefaultPii).toBe(false);
    expect(options.tracesSampleRate).toBe(0);
    expect(options.includeLocalVariables).toBe(false);
    expect(options.beforeBreadcrumb()).toBeNull();
    expect(options.beforeSendTransaction()).toBeNull();
  });

  it("scrubs every event", () => {
    const out = JSON.stringify(options.beforeSend(dirtyEvent()));
    for (const value of forbidden) expect(out).not.toContain(value);
  });
});
