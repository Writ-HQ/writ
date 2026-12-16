import * as client from "openid-client";
import { NextResponse, type NextRequest } from "next/server";

import type { Locale } from "../../i18n/routing";
import type { AuthConfig, AuthConfigResult } from "./config";
import { authorizationUrl, endSessionUrl, exchangeCode, isProviderUnavailable, revoke, type Discover } from "./oidc";
import { problemPath, type SignInProblem } from "./paths";
import { isLocale, localeOfPath, localeOr, safeReturnTo } from "./return-to";
import { CookieTooLargeError, cookieNames, openSession, openSignIn, SESSION_MAX_AGE_SECONDS, sealSession, sealSignIn, SIGN_IN_MAX_AGE_SECONDS, SIGN_UP_MAX_AGE_SECONDS } from "./session";

// The three sign-in routes, as functions of the request and their
// dependencies so that tests can run them without a network. The files in
// src/app/api/auth only pass the real dependencies in.
//
// Nothing here logs a token, a code or anything about the person: only
// which step failed and why.

export type RouteDeps = {
  config: AuthConfigResult;
  discover: Discover;
  now: () => number;
};

/** How long to wait for Zitadel to revoke a refresh token (sign-out, or a refused sign-in). */
const REVOKE_TIMEOUT_MS = 3000;

/**
 * Whether the browser asked in the background: Next.js prefetching or
 * fetching a page whose sign-in check sends here (the framed preview's
 * links into the app do), or a frame. Such a request must not start a
 * sign-in: each would ask Zitadel for one and replace the attempt of the
 * visitor's real sign-in in another tab, whose callback then fails. Next.js
 * loads the address as a page itself when the answer is not one of its own.
 */
function backgroundRequest(request: NextRequest): boolean {
  const h = request.headers;
  if (h.has("rsc") || h.has("next-router-prefetch") || h.get("purpose") === "prefetch") return true;
  const dest = h.get("sec-fetch-dest");
  return dest !== null && dest !== "document";
}

/** GET /api/auth/login: start a sign-in at Zitadel. */
export async function startSignIn(request: NextRequest, deps: RouteDeps): Promise<NextResponse> {
  if (backgroundRequest(request)) return noStore(new NextResponse(null, { status: 204 }));
  const params = request.nextUrl.searchParams;
  const rawReturnTo = params.get("returnTo");
  const requested = params.get("locale");
  const locale: Locale = isLocale(requested) ? requested : (localeOfPath(rawReturnTo ?? "") ?? localeOr(null));
  const returnTo = safeReturnTo(rawReturnTo, locale);
  // Whether Zitadel lets anyone register is its own setting ("Register
  // allowed").
  const prompt = params.get("screen") === "signup" ? "create" : params.get("prompt") === "login" ? "login" : undefined;

  const config = configured(deps, "login");
  if (!config) return toProblem(request, locale, "not-set-up");

  let oidc;
  try {
    oidc = await deps.discover(config);
  } catch (error) {
    console.error("sign-in: identity provider unreachable", summarize(error));
    // To APP_URL, not the request's origin: behind a load balancer the
    // server sees its own address (0.0.0.0:3000), not the site's.
    return toProblem(request, locale, "unavailable", config);
  }

  const codeVerifier = client.randomPKCECodeVerifier();
  const state = client.randomState();
  const nonce = client.randomNonce();
  const target = authorizationUrl(oidc, config, {
    codeChallenge: await client.calculatePKCECodeChallenge(codeVerifier),
    state,
    nonce,
    locale,
    prompt,
  });

  const response = noStore(NextResponse.redirect(target));
  const { signIn } = cookieNames(config);
  const maxAge = prompt === "create" ? SIGN_UP_MAX_AGE_SECONDS : SIGN_IN_MAX_AGE_SECONDS;
  const sealed = await sealSignIn({ codeVerifier, state, nonce, returnTo, locale }, config, deps.now(), maxAge);
  response.cookies.set(signIn.name, sealed, { ...signIn.options, maxAge });
  return response;
}

/** GET /api/auth/callback: Zitadel sends the visitor back here with a code. */
export async function finishSignIn(request: NextRequest, deps: RouteDeps): Promise<NextResponse> {
  const config = configured(deps, "callback");
  if (!config) return toProblem(request, localeOr(null), "not-set-up");

  const { session: sessionCookie, signIn } = cookieNames(config);
  const now = deps.now();
  const attempt = await openSignIn(request.cookies.get(signIn.name)?.value, config, now);
  const fail = (locale: Locale, problem: SignInProblem) => {
    const response = toProblem(request, locale, problem, config);
    clear(response, signIn);
    return response;
  };

  if (!attempt) {
    // Expired (over ten minutes at Zitadel, or an hour signing up), started in another browser,
    // or already used.
    console.warn("sign-in: callback without a valid sign-in attempt");
    return fail(localeOr(null), "failed");
  }

  const params = request.nextUrl.searchParams;
  const error = params.get("error");
  if (error) {
    console.warn("sign-in: provider returned an error", { error });
    return fail(attempt.locale, error === "access_denied" ? "cancelled" : "failed");
  }

  let signedIn;
  try {
    const oidc = await deps.discover(config);
    signedIn = await exchangeCode(oidc, config, params, attempt, now);
  } catch (error) {
    console.error("sign-in: code exchange failed", summarize(error));
    return fail(attempt.locale, isProviderUnavailable(error) ? "unavailable" : "failed");
  }

  if (config.requireMfa && !signedIn.amr.includes("mfa")) {
    // The sign-in did not include a second factor, whatever let it through.
    // The tokens are thrown away and the refresh token revoked.
    console.warn("sign-in: the ID token shows no second factor", { amr: signedIn.amr });
    if (signedIn.tokens.refreshToken) {
      try {
        await withTimeout(revoke(await deps.discover(config), signedIn.tokens.refreshToken), REVOKE_TIMEOUT_MS);
      } catch (error) {
        console.error("sign-in: could not revoke the refused sign-in's refresh token", summarize(error));
      }
    }
    return fail(attempt.locale, "rejected");
  }

  let sealed;
  try {
    sealed = await sealSession({ sub: signedIn.sub, ...signedIn.tokens, signedInAt: now }, config, now);
  } catch (error) {
    if (!(error instanceof CookieTooLargeError)) throw error;
    console.error("sign-in: tokens too large for the session cookie", error.message);
    return fail(attempt.locale, "failed");
  }

  const response = noStore(NextResponse.redirect(new URL(attempt.returnTo, config.appUrl)));
  response.cookies.set(sessionCookie.name, sealed, { ...sessionCookie.options, maxAge: SESSION_MAX_AGE_SECONDS });
  clear(response, signIn);
  return response;
}

/**
 * POST /api/auth/logout: end the session here and at Zitadel. POST only,
 * from this site only, so that another site cannot sign people out.
 */
export async function signOut(request: NextRequest, deps: RouteDeps): Promise<NextResponse> {
  const config = deps.config.ok ? deps.config.config : undefined;
  const expectedOrigin = config?.appUrl.origin ?? request.nextUrl.origin;
  if (!isSameOrigin(request, expectedOrigin)) {
    return noStore(new NextResponse(null, { status: 403 }));
  }

  const form = await request.formData().catch(() => undefined);
  const value = form?.get("locale");
  const locale = localeOr(typeof value === "string" ? value : null);
  const home = new URL(`/${locale}`, expectedOrigin);
  if (!config) return noStore(NextResponse.redirect(home, 303));

  const { session: sessionCookie } = cookieNames(config);
  const session = await openSession(request.cookies.get(sessionCookie.name)?.value, config, deps.now());

  let target = home;
  try {
    const oidc = await deps.discover(config);
    if (session?.refreshToken) {
      // Best effort: signing out here must not wait on, or fail with, Zitadel.
      await withTimeout(revoke(oidc, session.refreshToken), REVOKE_TIMEOUT_MS).catch((error) =>
        console.warn("sign-out: refresh token not revoked", summarize(error)),
      );
    }
    target = endSessionUrl(oidc, home.href, locale);
  } catch (error) {
    console.warn("sign-out: identity provider unreachable; signed out of Writ only", summarize(error));
  }

  const response = noStore(NextResponse.redirect(target, 303));
  clear(response, sessionCookie);
  return response;
}

function configured(deps: RouteDeps, step: string): AuthConfig | undefined {
  if (deps.config.ok) return deps.config.config;
  // The names of missing settings, never their values.
  console.error(`sign-in (${step}): not set up`, { problems: deps.config.problems });
  return undefined;
}

function toProblem(request: NextRequest, locale: Locale, problem: SignInProblem, config?: AuthConfig): NextResponse {
  const base = config?.appUrl ?? request.nextUrl.origin;
  return noStore(NextResponse.redirect(new URL(problemPath(locale, problem), base)));
}

/** Deletes a cookie. The attributes must match, or a __Host- cookie is not replaced. */
function clear(response: NextResponse, cookie: { name: string; options: Record<string, unknown> }): void {
  response.cookies.set(cookie.name, "", { ...cookie.options, maxAge: 0 });
}

function noStore(response: NextResponse): NextResponse {
  response.headers.set("Cache-Control", "no-store");
  return response;
}

function isSameOrigin(request: NextRequest, expected: string): boolean {
  const origin = request.headers.get("origin");
  if (origin) return origin === expected;
  return request.headers.get("sec-fetch-site") === "same-origin";
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(`timed out after ${ms} ms`)), ms);
  });
  return Promise.race([promise, timeout]).finally(() => clearTimeout(timer));
}

// What went wrong, without anything from the response body that could
// carry personal data.
function summarize(error: unknown): Record<string, unknown> {
  if (error instanceof client.ResponseBodyError) return { kind: "response", status: error.status, error: error.error };
  if (error instanceof client.AuthorizationResponseError) return { kind: "authorization", error: error.error };
  if (error instanceof Error) {
    const status = error.cause instanceof Response ? error.cause.status : undefined;
    // openid-client wraps oauth4webapi's error, whose message says which
    // check failed; a fixed text, never the token's claims (its own cause).
    const reason = error.cause instanceof Error ? error.cause.message : undefined;
    return { kind: error.name, message: error.message, reason, code: (error as { code?: unknown }).code, status };
  }
  return { kind: typeof error };
}
