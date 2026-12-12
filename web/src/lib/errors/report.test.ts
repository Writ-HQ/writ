import { describe, expect, it, vi } from "vitest";

import { errorReport, errorType, parseStack, reportSettings, requestKind, sendErrorReport } from "./report";

// Fictional values that must never leave the server.
const email = "jane.doe@example.ca";

const stack = [
  `TypeError: Cannot read properties of undefined (reading '${email}')`,
  "    at ContactsPage (/srv/writ/web/.next/server/app/[locale]/app/contacts/page.js:12:34)",
  "    at async renderToStream (/srv/writ/web/node_modules/next/dist/server/render.js:900:5)",
  "    at /srv/writ/web/.next/server/chunks/123.js:7:1",
  "    at node:internal/process/task_queues:95:5",
].join("\n");

describe("the web app's error reports", () => {
  it("reads a V8 stack outermost first, without the message", () => {
    const frames = parseStack(stack);
    expect(frames).toEqual([
      { function: "", file: "node:internal/process/task_queues", line: 95, in_app: false },
      { function: "", file: ".next/server/chunks/123.js", line: 7, in_app: true },
      { function: "renderToStream", file: "node_modules/next/dist/server/render.js", line: 900, in_app: false },
      { function: "ContactsPage", file: ".next/server/app/[locale]/app/contacts/page.js", line: 12, in_app: true },
    ]);
    expect(JSON.stringify(frames)).not.toContain(email);
    expect(parseStack(undefined)).toEqual([]);
    expect(parseStack("Error: only a message")).toEqual([]);
  });

  it("keeps the innermost 50 frames and drops query strings", () => {
    const deep = ["Error: x", ...Array.from({ length: 70 }, (_, i) => `    at f${i} (/srv/web/.next/server/a.js?v=${email}:${i + 1}:1)`)].join("\n");
    const frames = parseStack(deep);
    expect(frames).toHaveLength(50);
    expect(frames.at(-1)).toEqual({ function: "f0", file: ".next/server/a.js", line: 1, in_app: true });
    expect(JSON.stringify(frames)).not.toContain(email);
  });

  it("names the error's class, never its message", () => {
    expect(errorType(new TypeError(email))).toBe("TypeError");
    class LoadFailed extends Error {}
    expect(errorType(new LoadFailed(email))).toBe("LoadFailed");
    expect(errorType(email)).toBe("string");
    expect(errorType(null)).toBe("null");
    expect(errorType({ message: email })).toBe("object");
  });

  it("knows the kinds of request", () => {
    expect(requestKind("render")).toBe("render");
    expect(requestKind("middleware")).toBe("proxy");
    expect(requestKind("browser")).toBeNull();
  });

  it("builds a report with the route's pattern", () => {
    const e = new TypeError(email);
    e.stack = stack;
    const r = errorReport(e, { routePath: "/[locale]/app/contacts/[id]", routeType: "render" }, "abc123");
    expect(r).toMatchObject({ type: "TypeError", kind: "render", route: "/[locale]/app/contacts/[id]", release: "abc123" });
    expect(r?.frames).toHaveLength(4);
    expect(JSON.stringify(r)).not.toContain(email);
    expect(errorReport(e, { routeType: "other" })).toBeNull();
  });

  it("is on only with the API's address and a long enough key", () => {
    const key = "k".repeat(32);
    expect(reportSettings({})).toBeNull();
    expect(reportSettings({ API_URL: "http://api" })).toBeNull();
    expect(reportSettings({ API_URL: "http://api", ERROR_REPORT_KEY: "short" })).toBeNull();
    expect(reportSettings({ API_URL: "http://api/", ERROR_REPORT_KEY: key })).toEqual({ apiUrl: "http://api", key, release: undefined });
  });

  it("sends with the key and never throws", async () => {
    const fetcher = vi.fn(async () => new Response(null, { status: 204 }));
    const settings = { apiUrl: "http://api", key: "k".repeat(32), release: "abc123" };
    await sendErrorReport(new Error(email), { routePath: "/[locale]/app", routeType: "action" }, settings, fetcher);
    expect(fetcher).toHaveBeenCalledOnce();
    const [url, init] = fetcher.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("http://api/v1/error-reports");
    expect((init.headers as Record<string, string>)["Writ-Error-Report-Key"]).toBe(settings.key);
    expect(String(init.body)).not.toContain(email);

    const failing = vi.fn(async () => {
      throw new Error("down");
    });
    await expect(sendErrorReport(new Error("x"), { routeType: "render" }, settings, failing)).resolves.toBeUndefined();

    const unused = vi.fn();
    await sendErrorReport(new Error("x"), { routeType: "render" }, null, unused);
    expect(unused).not.toHaveBeenCalled();
  });
});
