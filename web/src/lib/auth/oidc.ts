import * as client from "openid-client";

import type { Locale } from "../../i18n/routing";
import type { AuthConfig } from "./config";
import { CALLBACK_ROUTE } from "./paths";
import { RefreshRejectedError, type Refresher, type TokenSet } from "./refresh";

// The OpenID Connect client: authorization code with PKCE against Zitadel's
// hosted login, as a public client (no secret). Writ never sees a
// password. Built on openid-client; see docs/decisions/0011-web-sign-in.md.

/**
 * profile and email let the API fill in the user's name, address and
 * language from the userinfo endpoint (decision 0004); offline_access asks
 * for a refresh token.
 */
export const SCOPES = "openid profile email offline_access";

/** Seconds to wait for the identity provider before giving up. */
const TIMEOUT_SECONDS = 10;

/** Used when neither the token response nor the token says when it expires. */
const DEFAULT_LIFETIME_SECONDS = 5 * 60;

export type Oidc = client.Configuration;
export type Discover = (config: AuthConfig) => Promise<Oidc>;

let discovered: { key: string; oidc: Promise<Oidc> } | undefined;

/**
 * Options for talking to the provider. openid-client refuses plain http;
 * readAuthConfig allows it only for a loopback issuer, which is the local
 * Zitadel of docs/runbooks/zitadel-local.md (decision 0033).
 */
export function discoveryOptions(issuer: URL): client.DiscoveryRequestOptions {
  return {
    timeout: TIMEOUT_SECONDS,
    ...(issuer.protocol === "http:" ? { execute: [client.allowInsecureRequests] } : {}),
  };
}

/** The provider's metadata, fetched once per server instance. A failure is not kept. */
export const discover: Discover = (config) => {
  const key = `${config.issuer.href} ${config.clientId}`;
  if (discovered?.key === key) return discovered.oidc;
  const oidc = client.discovery(config.issuer, config.clientId, undefined, client.None(), discoveryOptions(config.issuer));
  discovered = { key, oidc };
  oidc.catch(() => {
    if (discovered?.oidc === oidc) discovered = undefined;
  });
  return oidc;
};

export function redirectUri(config: Pick<AuthConfig, "appUrl">): string {
  return new URL(CALLBACK_ROUTE, config.appUrl).href;
}

export type AuthorizationRequest = {
  codeChallenge: string;
  state: string;
  nonce: string;
  locale: Locale;
  /** "create" shows the registration form; "login" asks for credentials again. */
  prompt?: "create" | "login";
};

export function authorizationUrl(oidc: Oidc, config: AuthConfig, request: AuthorizationRequest): URL {
  return client.buildAuthorizationUrl(oidc, {
    redirect_uri: redirectUri(config),
    scope: SCOPES,
    code_challenge: request.codeChallenge,
    code_challenge_method: "S256",
    state: request.state,
    nonce: request.nonce,
    // Zitadel shows its login in this language (it falls back to the
    // browser's languages if it does not have it).
    ui_locales: request.locale,
    ...(request.prompt ? { prompt: request.prompt } : {}),
  });
}

/** amr: how the user signed in, from the ID token (Zitadel: "pwd", "otp", "user", "mfa", …). */
export type SignedIn = { sub: string; amr: string[]; tokens: TokenSet };

/**
 * Exchanges the code in a callback for tokens, checking state, nonce and
 * the ID token. `search` is the callback's query string; the URL it is
 * matched against is built from APP_URL, never from the request's host.
 */
export async function exchangeCode(
  oidc: Oidc,
  config: AuthConfig,
  search: URLSearchParams,
  checks: { codeVerifier: string; state: string; nonce: string },
  now: number,
): Promise<SignedIn> {
  const callback = new URL(redirectUri(config));
  callback.search = search.toString();
  const response = await client.authorizationCodeGrant(oidc, callback, {
    pkceCodeVerifier: checks.codeVerifier,
    expectedState: checks.state,
    expectedNonce: checks.nonce,
    idTokenExpected: true,
  });
  const claims = response.claims();
  const sub = claims?.sub;
  if (!sub) throw new Error("ID token without a subject");
  const amr = Array.isArray(claims?.amr) ? claims.amr.filter((m): m is string => typeof m === "string") : [];
  return { sub, amr, tokens: tokenSet(response, now) };
}

/** Refreshes through the provider; a refused refresh token is a RefreshRejectedError. */
export function refresher(config: AuthConfig, getOidc: Discover = discover, now = nowSeconds): Refresher {
  return async (session) => {
    const oidc = await getOidc(config);
    let response: Awaited<ReturnType<typeof client.refreshTokenGrant>>;
    try {
      response = await client.refreshTokenGrant(oidc, session.refreshToken ?? "");
    } catch (error) {
      if (error instanceof client.ResponseBodyError && (error.error === "invalid_grant" || error.status === 401)) {
        throw new RefreshRejectedError(`refresh refused: ${error.error}`);
      }
      throw error;
    }
    // A new ID token, if any, must be for the same person.
    const sub = response.claims()?.sub;
    if (sub !== undefined && sub !== session.sub) throw new RefreshRejectedError("refresh returned another subject");
    return tokenSet(response, now());
  };
}

/** Revokes a refresh token, so that it is useless even if the cookie was copied. */
export async function revoke(oidc: Oidc, refreshToken: string): Promise<void> {
  await client.tokenRevocation(oidc, refreshToken, { token_type_hint: "refresh_token" });
}

/**
 * Zitadel's end-session URL. client_id (added by openid-client) is enough
 * for Zitadel to accept the post-logout redirect, so no ID token is kept.
 */
export function endSessionUrl(oidc: Oidc, postLogoutRedirectUri: string, locale: Locale): URL {
  return client.buildEndSessionUrl(oidc, { post_logout_redirect_uri: postLogoutRedirectUri, ui_locales: locale });
}

/**
 * True when an error means the provider could not be reached or failed on
 * its side (network, timeout, 5xx), rather than refused the request.
 */
export function isProviderUnavailable(error: unknown): boolean {
  if (error instanceof TypeError) return true; // fetch failed
  if (error instanceof DOMException && (error.name === "TimeoutError" || error.name === "AbortError")) return true;
  if (error instanceof client.ResponseBodyError) return error.status >= 500;
  // openid-client reports a non-JSON or unexpected status as a ClientError
  // whose cause is the response.
  if (error instanceof client.ClientError && error.cause instanceof Response) return error.cause.status >= 500;
  return false;
}

export function nowSeconds(): number {
  return Math.floor(Date.now() / 1000);
}

function tokenSet(response: client.TokenEndpointResponse & client.TokenEndpointResponseHelpers, now: number): TokenSet {
  return {
    accessToken: response.access_token,
    accessTokenExpiresAt: now + (response.expiresIn() ?? lifetimeFromToken(response.access_token, now) ?? DEFAULT_LIFETIME_SECONDS),
    ...(response.refresh_token ? { refreshToken: response.refresh_token } : {}),
  };
}

// The access token is a JWT (decision 0004). Its exp is read, not trusted:
// only to know when to refresh. The API verifies the token.
function lifetimeFromToken(token: string, now: number): number | undefined {
  try {
    const payload = JSON.parse(Buffer.from(token.split(".")[1] ?? "", "base64url").toString("utf8")) as { exp?: unknown };
    return typeof payload.exp === "number" ? Math.max(0, payload.exp - now) : undefined;
  } catch {
    return undefined;
  }
}
