import { NextRequest } from "next/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { createProxy } from "../proxy-handler";
import type { AuthConfig } from "./config";
import { refresher } from "./oidc";
import { protectApp, type ProtectDeps } from "./protect";
import { resetSharedRefreshes } from "./refresh";
import { cookieNames, openSession, sealSession, type Session } from "./session";
import { APP_URL, fakeZitadel, testConfig, type FakeZitadel } from "./testing";

const now = () => Math.floor(Date.now() / 1000);

let zitadel: FakeZitadel;
let config: AuthConfig;
let deps: ProtectDeps;

beforeEach(async () => {
  resetSharedRefreshes();
  zitadel = await fakeZitadel();
  config = testConfig();
  deps = { config: () => ({ ok: true, config }), refresher: (c) => refresher(c, zitadel.discover, now), now };
  vi.spyOn(console, "error").mockImplementation(() => {});
});

const name = () => cookieNames(config).session.name;

// Fictional tokens. The refresh token is one the fake provider accepts.
function session(expiresIn: number, refreshToken = "rt-live"): Session {
  zitadel.state.refreshTokens.add(refreshToken);
  return { sub: "user-123", accessToken: "at-old", accessTokenExpiresAt: now() + expiresIn, refreshToken, signedInAt: now() - 600 };
}

async function request(path: string, s?: Session | string) {
  const value = typeof s === "string" ? s : s ? await sealSession(s, config, now()) : undefined;
  return new NextRequest(new URL(path, APP_URL), { headers: value ? { cookie: `${name()}=${value}` } : {} });
}

describe("protectApp", () => {
  it("leaves every page outside /[locale]/app alone", async () => {
    for (const path of ["/", "/en", "/fr/login", "/en/preview", "/en/waitlist", "/en/apple"]) {
      expect((await protectApp(await request(path), deps)).kind).toBe("continue");
    }
  });

  it("sends a signed-out visitor to sign in, and back to the same page afterwards", async () => {
    const result = await protectApp(await request("/fr/app/contacts?tag=volunteer&_rsc=abc"), deps);
    expect(result.kind).toBe("redirect");
    if (result.kind !== "redirect") return;
    const target = new URL(result.response.headers.get("location")!);
    expect(target.pathname).toBe("/api/auth/login");
    expect(target.searchParams.get("locale")).toBe("fr");
    expect(target.searchParams.get("returnTo")).toBe("/fr/app/contacts?tag=volunteer");
  });

  it("clears a cookie it cannot open, and sends the visitor to sign in", async () => {
    const result = await protectApp(await request("/en/app", "garbage"), deps);
    expect(result.kind).toBe("redirect");
    if (result.kind !== "redirect") return;
    expect(result.response.headers.get("set-cookie")).toMatch(new RegExp(`${name()}=;.*Max-Age=0`));
  });

  it("lets a signed-in user through without refreshing a fresh token", async () => {
    const result = await protectApp(await request("/en/app", session(3000)), deps);
    expect(result.kind).toBe("continue");
    expect(zitadel.state.tokenRequests).toBe(0);
  });

  it("refreshes a token about to expire, for this request and the browser", async () => {
    // The session's own sign-in time, read once: reading the clock again
    // later fails whenever a second ticks over in between.
    const before = session(120);
    const req = await request("/en/app/inbox", before);
    const result = await protectApp(req, deps);
    expect(result.kind).toBe("continue");
    expect(zitadel.state.tokenRequests).toBe(1);

    // The page rendered now reads the new session from the request...
    const forwarded = await openSession(req.cookies.get(name())?.value, config, now());
    expect(forwarded?.accessToken).toMatch(/^at-/);
    expect(forwarded?.accessToken).not.toBe("at-old");
    expect(forwarded?.refreshToken).not.toBe("rt-live");
    expect(forwarded?.signedInAt).toBe(before.signedInAt);
  });

  it("ends the session when the refresh token is refused and the token has expired", async () => {
    const expired = { ...session(-60), refreshToken: "rt-dead" };
    const result = await protectApp(await request("/en/app", expired), deps);
    expect(result.kind).toBe("redirect");
    if (result.kind !== "redirect") return;
    expect(new URL(result.response.headers.get("location")!).pathname).toBe("/api/auth/login");
    expect(result.response.headers.get("set-cookie")).toMatch(/Max-Age=0/);
  });

  it("does not sign the user out when Zitadel is down: it says the service is unavailable", async () => {
    zitadel.state.tokenStatus = 503;
    const result = await protectApp(await request("/fr/app", session(-60)), deps);
    expect(result.kind).toBe("redirect");
    if (result.kind !== "redirect") return;
    expect(new URL(result.response.headers.get("location")!).pathname).toBe("/fr/sign-in/unavailable");
    expect(result.response.headers.get("set-cookie")).toBeNull();
  });

  it("says sign-in is not set up when settings are missing, and lets nobody in", async () => {
    const result = await protectApp(await request("/en/app", session(3000)), { ...deps, config: () => ({ ok: false, problems: ["SESSION_SECRET is not set"] }) });
    expect(result.kind).toBe("redirect");
    if (result.kind !== "redirect") return;
    expect(new URL(result.response.headers.get("location")!).pathname).toBe("/en/sign-in/not-set-up");
  });
});

describe("proxy", () => {
  const proxy = () => createProxy(deps);

  it("passes a refreshed session to the page and sets it in the browser", async () => {
    const response = await proxy()(await request("/en/app", session(60)));
    // To the page: next-intl forwards the request's cookies.
    const forwarded = response.headers.get("x-middleware-request-cookie") ?? "";
    const value = forwarded.split("; ").find((c) => c.startsWith(`${name()}=`))!.slice(name().length + 1);
    expect((await openSession(value, config, now()))?.accessToken).not.toBe("at-old");
    // To the browser, with the session's remaining lifetime.
    const setCookie = response.headers.get("set-cookie") ?? "";
    expect(setCookie).toContain(`${name()}=${value}`);
    expect(setCookie).toMatch(/HttpOnly/i);
    expect(setCookie).toMatch(/Max-Age=4\d{4}/);
  });

  it("still adds the locale prefix, and protects the app once it has one", async () => {
    const home = await proxy()(await request("/"));
    expect(new URL(home.headers.get("location")!).pathname).toBe("/en");

    const app = await proxy()(await request("/app"));
    expect(new URL(app.headers.get("location")!).pathname).toBe("/en/app");

    const prefixed = await proxy()(await request("/en/app"));
    expect(new URL(prefixed.headers.get("location")!).pathname).toBe("/api/auth/login");
  });

  it("lets public pages through without a session", async () => {
    const response = await proxy()(await request("/en/preview"));
    expect(response.headers.get("location")).toBeNull();
    expect(response.headers.get("x-middleware-next")).toBe("1");
  });
});
