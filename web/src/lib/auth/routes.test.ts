import { NextRequest, type NextResponse } from "next/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AuthConfig } from "./config";
import { finishSignIn, signOut, startSignIn, type RouteDeps } from "./routes";
import { cookieNames, openSession, sealSession } from "./session";
import { APP_URL, CLIENT_ID, fakeZitadel, ISSUER, testConfig, type FakeZitadel } from "./testing";

const now = () => Math.floor(Date.now() / 1000);

let zitadel: FakeZitadel;
let config: AuthConfig;
let deps: RouteDeps;

beforeEach(async () => {
  zitadel = await fakeZitadel();
  config = testConfig();
  deps = { config: { ok: true, config }, discover: zitadel.discover, now };
  // The routes log failures; keep test output quiet.
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
});

const names = () => cookieNames(config);

function get(path: string, cookies: Record<string, string> = {}) {
  return new NextRequest(new URL(path, APP_URL), { headers: cookieHeader(cookies) });
}

function cookieHeader(cookies: Record<string, string>): Record<string, string> {
  const header = Object.entries(cookies)
    .map(([k, v]) => `${k}=${v}`)
    .join("; ");
  return header ? { cookie: header } : {};
}

function location(response: NextResponse): URL {
  return new URL(response.headers.get("location") ?? "");
}

/** Runs the whole sign-in: start, the provider's page, the callback. */
async function signIn(startPath = "/api/auth/login?locale=fr&returnTo=/fr/app/contacts") {
  const started = await startSignIn(get(startPath), deps);
  const attempt = started.cookies.get(names().signIn.name)!.value;
  const back = zitadel.authorize(started.headers.get("location")!);
  const finished = await finishSignIn(get(`/api/auth/callback?${back}`, { [names().signIn.name]: attempt }), deps);
  return { started, finished };
}

describe("GET /api/auth/login", () => {
  it("redirects to Zitadel with PKCE, state, nonce and the visitor's language", async () => {
    const response = await startSignIn(get("/api/auth/login?locale=fr&returnTo=/fr/app/contacts"), deps);
    const target = location(response);
    expect(target.origin + target.pathname).toBe(`${ISSUER}/oauth/v2/authorize`);
    const p = target.searchParams;
    expect(p.get("client_id")).toBe(CLIENT_ID);
    expect(p.get("response_type")).toBe("code");
    expect(p.get("redirect_uri")).toBe(`${APP_URL}/api/auth/callback`);
    expect(p.get("scope")).toBe("openid profile email offline_access");
    expect(p.get("code_challenge_method")).toBe("S256");
    expect(p.get("code_challenge")).toMatch(/^[\w-]{43}$/);
    expect(p.get("state")).toMatch(/^[\w-]{20,}$/);
    expect(p.get("nonce")).toMatch(/^[\w-]{20,}$/);
    expect(p.get("ui_locales")).toBe("fr");
    expect(p.has("prompt")).toBe(false);
    expect(response.headers.get("cache-control")).toBe("no-store");
  });

  it("starts nothing for a prefetch, a router fetch or a frame, so another tab's sign-in is kept", async () => {
    const background: Record<string, string>[] = [{ rsc: "1" }, { "next-router-prefetch": "1" }, { purpose: "prefetch" }, { "sec-fetch-dest": "empty" }, { "sec-fetch-dest": "iframe" }];
    for (const headers of background) {
      const request = new NextRequest(new URL("/api/auth/login?locale=en", APP_URL), { headers });
      const response = await startSignIn(request, deps);
      expect(response.status, JSON.stringify(headers)).toBe(204);
      expect(response.headers.get("set-cookie")).toBeNull();
      expect(response.headers.get("cache-control")).toBe("no-store");
    }
    // A page load, as when the browser goes there itself, starts one.
    const page = new NextRequest(new URL("/api/auth/login?locale=en", APP_URL), { headers: { "sec-fetch-dest": "document" } });
    const response = await startSignIn(page, deps);
    expect(response.status).toBe(307);
    expect(response.headers.get("set-cookie")).toContain(`${names().signIn.name}=`);
  });

  it("keeps the attempt in a short-lived cookie only the sign-in routes receive", async () => {
    const response = await startSignIn(get("/api/auth/login?locale=en"), deps);
    const header = response.headers.get("set-cookie") ?? "";
    expect(header).toContain(`${names().signIn.name}=`);
    expect(header).toMatch(/Path=\/api\/auth/);
    expect(header).toMatch(/HttpOnly/i);
    expect(header).toMatch(/Secure/i);
    expect(header).toMatch(/SameSite=lax/i);
    expect(header).toMatch(/Max-Age=600/);
  });

  it("takes the language from the return path when none is given", async () => {
    const response = await startSignIn(get("/api/auth/login?returnTo=/fr/app"), deps);
    expect(location(response).searchParams.get("ui_locales")).toBe("fr");
  });

  it("opens Zitadel's registration form for sign-up", async () => {
    const shown = await startSignIn(get("/api/auth/login?locale=en&screen=signup"), deps);
    expect(location(shown).searchParams.get("prompt")).toBe("create");

    expect(shown.headers.get("set-cookie")).toMatch(/Max-Age=3600/i);
  });

  it("asks for credentials again with prompt=login, and accepts no other prompt", async () => {
    const again = await startSignIn(get("/api/auth/login?locale=en&prompt=login"), deps);
    expect(location(again).searchParams.get("prompt")).toBe("login");
    const none = await startSignIn(get("/api/auth/login?locale=en&prompt=none"), deps);
    expect(location(none).searchParams.has("prompt")).toBe(false);
  });

  it("says sign-in is not set up when settings are missing", async () => {
    const response = await startSignIn(get("/api/auth/login?locale=fr"), { ...deps, config: { ok: false, problems: ["OIDC_ISSUER is not set"] } });
    expect(location(response).pathname).toBe("/fr/sign-in/not-set-up");
    expect(response.headers.get("set-cookie")).toBeNull();
  });

  it("says the service is unavailable when Zitadel cannot be reached", async () => {
    const response = await startSignIn(get("/api/auth/login?locale=fr"), { ...deps, discover: () => Promise.reject(new TypeError("fetch failed")) });
    expect(location(response).pathname).toBe("/fr/sign-in/unavailable");
  });

  it("sends the unavailable page to APP_URL, not the server's own address", async () => {
    // Behind a load balancer, the server sees the address it listens on.
    const request = new NextRequest(new URL("/api/auth/login?locale=fr", "http://0.0.0.0:3000"));
    const response = await startSignIn(request, { ...deps, discover: () => Promise.reject(new TypeError("fetch failed")) });
    expect(location(response).origin).toBe(APP_URL);
  });
});

describe("GET /api/auth/callback", () => {
  it("signs the user in and returns them to where they were going", async () => {
    const { finished } = await signIn();
    expect(location(finished).href).toBe(`${APP_URL}/fr/app/contacts`);

    const sealed = finished.cookies.get(names().session.name)?.value;
    const session = await openSession(sealed, config, now());
    expect(session).toMatchObject({ sub: "user-123", accessToken: expect.stringMatching(/^at-/), refreshToken: expect.stringMatching(/^rt-/) });
    expect(session!.accessTokenExpiresAt - now()).toBeGreaterThan(3500);
    expect(session!.signedInAt).toBeLessThanOrEqual(now());
  });

  it("sets the session cookie httpOnly, Secure, SameSite=Lax, host-only, for 12 hours", async () => {
    const { finished } = await signIn();
    const header = finished.headers.get("set-cookie") ?? "";
    const session = header.split(/,(?=\s*[\w-]+=)/).find((c) => c.trim().startsWith("__Host-writ-session="))!;
    expect(session).toMatch(/HttpOnly/i);
    expect(session).toMatch(/Secure/i);
    expect(session).toMatch(/SameSite=lax/i);
    expect(session).toMatch(/Path=\//);
    expect(session).not.toMatch(/Domain=/i);
    expect(session).toMatch(/Max-Age=43200/);
  });

  it("clears the sign-in attempt, so the callback cannot be replayed", async () => {
    const { finished } = await signIn();
    expect(finished.cookies.get(names().signIn.name)?.value).toBe("");
  });

  it("never sends the user to another site, whatever the link said", async () => {
    const { finished } = await signIn("/api/auth/login?locale=en&returnTo=//evil.example/en/app");
    expect(location(finished).href).toBe(`${APP_URL}/en/app`);
  });

  it("rejects a callback whose state does not match the attempt", async () => {
    const started = await startSignIn(get("/api/auth/login?locale=fr"), deps);
    const attempt = started.cookies.get(names().signIn.name)!.value;
    const back = zitadel.authorize(started.headers.get("location")!);
    back.set("state", "forged");
    const response = await finishSignIn(get(`/api/auth/callback?${back}`, { [names().signIn.name]: attempt }), deps);
    expect(location(response).pathname).toBe("/fr/sign-in/failed");
    expect(response.cookies.get(names().session.name)).toBeUndefined();
  });

  it("rejects an ID token with another nonce", async () => {
    zitadel.state.wrongNonce = true;
    const { finished } = await signIn();
    expect(location(finished).pathname).toBe("/fr/sign-in/failed");
    expect(finished.cookies.get(names().session.name)).toBeUndefined();
  });

  it("rejects a code exchanged with another verifier", async () => {
    const first = await startSignIn(get("/api/auth/login?locale=en"), deps);
    const second = await startSignIn(get("/api/auth/login?locale=en"), deps);
    // The code was issued for the first attempt; the browser holds the second.
    const back = zitadel.authorize(first.headers.get("location")!);
    back.set("state", location(second).searchParams.get("state")!);
    const response = await finishSignIn(get(`/api/auth/callback?${back}`, { [names().signIn.name]: second.cookies.get(names().signIn.name)!.value }), deps);
    expect(location(response).pathname).toBe("/en/sign-in/failed");
  });

  it("fails without the sign-in attempt cookie (expired, or another browser)", async () => {
    const started = await startSignIn(get("/api/auth/login?locale=fr"), deps);
    const back = zitadel.authorize(started.headers.get("location")!);
    const response = await finishSignIn(get(`/api/auth/callback?${back}`), deps);
    expect(location(response).pathname).toBe("/en/sign-in/failed");
    expect(zitadel.state.tokenRequests).toBe(0);
  });

  it("says the user cancelled when Zitadel reports access_denied", async () => {
    const started = await startSignIn(get("/api/auth/login?locale=fr"), deps);
    const attempt = started.cookies.get(names().signIn.name)!.value;
    const state = location(started).searchParams.get("state")!;
    const response = await finishSignIn(get(`/api/auth/callback?error=access_denied&state=${state}`, { [names().signIn.name]: attempt }), deps);
    expect(location(response).pathname).toBe("/fr/sign-in/cancelled");
  });

  it("refuses a sign-in whose ID token shows no second factor, and revokes its refresh token", async () => {
    zitadel.state.amr = ["pwd"];
    const { finished } = await signIn();
    expect(location(finished).pathname).toBe("/fr/sign-in/rejected");
    expect(finished.cookies.get(names().session.name)).toBeUndefined();
    expect(zitadel.state.revoked).toHaveLength(1);
    expect(zitadel.state.revoked[0]).toMatch(/^rt-/);
  });

  it("refuses an ID token without amr at all", async () => {
    zitadel.state.amr = undefined;
    const { finished } = await signIn();
    expect(location(finished).pathname).toBe("/fr/sign-in/rejected");
  });

  it("accepts a passkey sign-in (amr user and mfa)", async () => {
    zitadel.state.amr = ["user", "mfa"];
    const { finished } = await signIn();
    expect(location(finished).href).toBe(`${APP_URL}/fr/app/contacts`);
  });

  it("lets a password alone in only when the check is off (a local Zitadel without Force MFA)", async () => {
    zitadel.state.amr = ["pwd"];
    config = testConfig({ requireMfa: false });
    deps = { ...deps, config: { ok: true, config } };
    const { finished } = await signIn();
    expect(location(finished).href).toBe(`${APP_URL}/fr/app/contacts`);
  });

  it("says the service is unavailable when the token endpoint fails", async () => {
    zitadel.state.tokenStatus = 503;
    const { finished } = await signIn();
    expect(location(finished).pathname).toBe("/fr/sign-in/unavailable");
  });
});

describe("POST /api/auth/logout", () => {
  async function signedInCookie() {
    const t = now();
    const session = { sub: "user-123", accessToken: "at-1", accessTokenExpiresAt: t + 3600, refreshToken: "rt-1", signedInAt: t };
    return { [names().session.name]: await sealSession(session, config, t) };
  }

  function post(cookies: Record<string, string>, headers: Record<string, string>, locale = "fr") {
    return new NextRequest(new URL("/api/auth/logout", APP_URL), {
      method: "POST",
      headers: { ...cookieHeader(cookies), "content-type": "application/x-www-form-urlencoded", ...headers },
      body: new URLSearchParams({ locale }).toString(),
    });
  }

  it("ends the session, revokes the refresh token and signs out of Zitadel", async () => {
    const response = await signOut(post(await signedInCookie(), { origin: APP_URL }), deps);
    expect(response.status).toBe(303);
    const target = location(response);
    expect(target.origin + target.pathname).toBe(`${ISSUER}/oidc/v1/end_session`);
    expect(target.searchParams.get("client_id")).toBe(CLIENT_ID);
    expect(target.searchParams.get("post_logout_redirect_uri")).toBe(`${APP_URL}/fr`);
    expect(target.searchParams.get("ui_locales")).toBe("fr");
    expect(target.searchParams.has("id_token_hint")).toBe(false);
    expect(zitadel.state.revoked).toEqual(["rt-1"]);

    const cleared = response.headers.get("set-cookie") ?? "";
    expect(cleared).toMatch(/__Host-writ-session=;/);
    expect(cleared).toMatch(/Max-Age=0/);
    expect(cleared).toMatch(/Secure/i);
    expect(cleared).toMatch(/Path=\//);
  });

  it("accepts a same-origin form post without an Origin header", async () => {
    const response = await signOut(post(await signedInCookie(), { "sec-fetch-site": "same-origin" }), deps);
    expect(response.status).toBe(303);
  });

  it("refuses a sign-out started by another site", async () => {
    const cross = await signOut(post(await signedInCookie(), { origin: "https://evil.example" }), deps);
    expect(cross.status).toBe(403);
    expect(cross.headers.get("set-cookie")).toBeNull();

    const unknown = await signOut(post(await signedInCookie(), { "sec-fetch-site": "cross-site" }), deps);
    expect(unknown.status).toBe(403);
  });

  it("still signs out of Writ when Zitadel cannot be reached", async () => {
    const response = await signOut(post(await signedInCookie(), { origin: APP_URL }, "en"), {
      ...deps,
      discover: () => Promise.reject(new TypeError("fetch failed")),
    });
    expect(response.status).toBe(303);
    expect(location(response).href).toBe(`${APP_URL}/en`);
    expect(response.headers.get("set-cookie")).toMatch(/__Host-writ-session=;/);
  });
});
