// A fake Zitadel for tests: discovery, keys, token and revocation
// endpoints, answered in memory through openid-client's customFetch. Only
// fictional values. Not used by the app.

import { createHash, randomBytes } from "node:crypto";

import { exportJWK, generateKeyPair, SignJWT } from "jose";
import * as client from "openid-client";

import type { AuthConfig } from "./config";

export const ISSUER = "https://auth.example.test";
export const CLIENT_ID = "writ-web-test";
export const APP_URL = "https://app.example.test";

export function testConfig(overrides: Partial<AuthConfig> = {}): AuthConfig {
  return {
    appUrl: new URL(APP_URL),
    issuer: new URL(ISSUER),
    clientId: CLIENT_ID,
    keys: [new Uint8Array(randomBytes(32))],
    secure: true,
    requireMfa: true,
    ...overrides,
  };
}

type Grant = { challenge: string; nonce: string; redirectUri: string };

export type FakeZitadel = Awaited<ReturnType<typeof fakeZitadel>>;

export async function fakeZitadel() {
  const { publicKey, privateKey } = await generateKeyPair("RS256");
  const jwk = { ...(await exportJWK(publicKey)), kid: "key-1", alg: "RS256", use: "sig" };

  const state = {
    /** Codes issued by `authorize`, waiting to be exchanged. */
    codes: new Map<string, Grant>(),
    /** Refresh tokens that still work. */
    refreshTokens: new Set<string>(),
    revoked: [] as string[],
    /** Set to make the token endpoint answer with this status. */
    tokenStatus: 200,
    /** Set to put a different nonce in the next ID token. */
    wrongNonce: false,
    subject: "user-123",
    /** The ID token's amr: Zitadel's for a password and an authenticator app. */
    amr: ["pwd", "otp", "mfa"] as string[] | undefined,
    expiresIn: 3600,
    tokenRequests: 0,
  };

  const idToken = (nonce: string | undefined) =>
    new SignJWT({ ...(nonce ? { nonce } : {}), ...(state.amr ? { amr: state.amr } : {}) })
      .setProtectedHeader({ alg: "RS256", kid: "key-1" })
      .setIssuer(ISSUER)
      .setAudience(CLIENT_ID)
      .setSubject(state.subject)
      .setIssuedAt()
      .setExpirationTime("5m")
      .sign(privateKey);

  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

  const tokens = async (nonce: string | undefined) => {
    const refresh = `rt-${randomBytes(6).toString("hex")}`;
    state.refreshTokens.add(refresh);
    return json({
      access_token: `at-${randomBytes(6).toString("hex")}`,
      token_type: "Bearer",
      expires_in: state.expiresIn,
      refresh_token: refresh,
      id_token: await idToken(nonce),
    });
  };

  const fetch: client.CustomFetch = async (url, options) => {
    const { pathname } = new URL(url);
    if (pathname === "/.well-known/openid-configuration") {
      return json({
        issuer: ISSUER,
        authorization_endpoint: `${ISSUER}/oauth/v2/authorize`,
        token_endpoint: `${ISSUER}/oauth/v2/token`,
        revocation_endpoint: `${ISSUER}/oauth/v2/revoke`,
        end_session_endpoint: `${ISSUER}/oidc/v1/end_session`,
        jwks_uri: `${ISSUER}/oauth/v2/keys`,
        response_types_supported: ["code"],
        code_challenge_methods_supported: ["S256"],
        id_token_signing_alg_values_supported: ["RS256"],
        token_endpoint_auth_methods_supported: ["none", "client_secret_basic", "private_key_jwt"],
      });
    }
    if (pathname === "/oauth/v2/keys") return json({ keys: [jwk] });

    const form = new URLSearchParams(String(options.body ?? ""));
    if (pathname === "/oauth/v2/token") {
      state.tokenRequests++;
      if (state.tokenStatus !== 200) return json({ error: "server_error" }, state.tokenStatus);
      if (form.get("client_id") !== CLIENT_ID) return json({ error: "invalid_client" }, 401);

      if (form.get("grant_type") === "authorization_code") {
        const grant = state.codes.get(form.get("code") ?? "");
        state.codes.delete(form.get("code") ?? "");
        const verifier = form.get("code_verifier") ?? "";
        if (!grant || grant.redirectUri !== form.get("redirect_uri") || grant.challenge !== s256(verifier)) {
          return json({ error: "invalid_grant" }, 400);
        }
        return tokens(state.wrongNonce ? "another-nonce" : grant.nonce);
      }
      if (form.get("grant_type") === "refresh_token") {
        const used = form.get("refresh_token") ?? "";
        // Rotating: each refresh token works once.
        if (!state.refreshTokens.delete(used)) return json({ error: "invalid_grant" }, 400);
        return tokens(undefined);
      }
      return json({ error: "unsupported_grant_type" }, 400);
    }
    if (pathname === "/oauth/v2/revoke") {
      state.revoked.push(form.get("token") ?? "");
      return new Response(null, { status: 200 });
    }
    return new Response("not found", { status: 404 });
  };

  const discover = (config: AuthConfig) => client.discovery(config.issuer, config.clientId, undefined, client.None(), { [client.customFetch]: fetch });

  /**
   * Plays the sign-in page: takes the authorization URL Writ redirected
   * to and returns the query string Zitadel would send back.
   */
  const authorize = (authorizationUrl: string, { code = `code-${randomBytes(4).toString("hex")}` } = {}) => {
    const url = new URL(authorizationUrl);
    const p = url.searchParams;
    state.codes.set(code, { challenge: p.get("code_challenge") ?? "", nonce: p.get("nonce") ?? "", redirectUri: p.get("redirect_uri") ?? "" });
    return new URLSearchParams({ code, state: p.get("state") ?? "" });
  };

  return { state, fetch, discover, authorize };
}

function s256(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}
