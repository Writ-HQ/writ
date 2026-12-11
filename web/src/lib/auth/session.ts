import { createHash } from "node:crypto";

import { decodeProtectedHeader, EncryptJWT, jwtDecrypt, type JWTPayload } from "jose";

import type { Locale } from "../../i18n/routing";
import type { AuthConfig } from "./config";

// The signed-in session and the short-lived sign-in attempt, each sealed in
// its own cookie: encrypted and authenticated with AES-256-GCM (JWE, "dir"),
// so the browser can neither read nor change them. Tokens never reach
// client JavaScript: both cookies are httpOnly. See
// docs/decisions/0011-web-sign-in.md.

/** A session ends this long after sign-in, however often it is refreshed. */
export const SESSION_MAX_AGE_SECONDS = 12 * 60 * 60;

/** How long a visitor has to finish signing in at Zitadel. */
export const SIGN_IN_MAX_AGE_SECONDS = 10 * 60;

/** The same for creating an account: an emailed code, a password, a second step. */
export const SIGN_UP_MAX_AGE_SECONDS = 60 * 60;

/**
 * Browsers drop cookies over about 4096 bytes, name and attributes
 * included, without saying so, and the visitor would then be sent to sign
 * in again and again. Refuse to write anything close to that.
 */
export const MAX_COOKIE_VALUE_BYTES = 3800;

export type Session = {
  /** The user's subject identifier at the identity provider. */
  sub: string;
  accessToken: string;
  /** Unix seconds. */
  accessTokenExpiresAt: number;
  /** Absent if the provider issued none; the session then ends with the access token. */
  refreshToken?: string;
  /** Unix seconds. The session ends SESSION_MAX_AGE_SECONDS later. */
  signedInAt: number;
};

/** What the callback needs to finish a sign-in it started. */
export type SignInAttempt = {
  codeVerifier: string;
  state: string;
  nonce: string;
  /** Where to go afterwards: a path already checked by safeReturnTo. */
  returnTo: string;
  locale: Locale;
};

const SESSION_TYPE = "writ-session+jwt";
const SIGN_IN_TYPE = "writ-sign-in+jwt";

export class CookieTooLargeError extends Error {
  constructor(bytes: number) {
    super(`sealed cookie is ${bytes} bytes, over the ${MAX_COOKIE_VALUE_BYTES}-byte limit`);
    this.name = "CookieTooLargeError";
  }
}

type Keys = Pick<AuthConfig, "keys">;

export function sessionExpiresAt(session: Pick<Session, "signedInAt">): number {
  return session.signedInAt + SESSION_MAX_AGE_SECONDS;
}

export function sealSession(session: Session, config: Keys, now: number): Promise<string> {
  return seal({ ...session }, SESSION_TYPE, sessionExpiresAt(session), config, now);
}

/** The session in a cookie, or null if it is missing, damaged, forged or over. */
export async function openSession(value: string | undefined, config: Keys, now: number): Promise<Session | null> {
  const p = await open(value, SESSION_TYPE, config, now);
  if (!p) return null;
  const { sub, accessToken, accessTokenExpiresAt, refreshToken, signedInAt } = p;
  if (
    typeof sub !== "string" ||
    sub === "" ||
    typeof accessToken !== "string" ||
    accessToken === "" ||
    typeof accessTokenExpiresAt !== "number" ||
    typeof signedInAt !== "number" ||
    (refreshToken !== undefined && typeof refreshToken !== "string")
  ) {
    return null;
  }
  return { sub, accessToken, accessTokenExpiresAt, signedInAt, ...(refreshToken ? { refreshToken } : {}) };
}

export function sealSignIn(attempt: SignInAttempt, config: Keys, now: number, maxAge = SIGN_IN_MAX_AGE_SECONDS): Promise<string> {
  return seal({ ...attempt }, SIGN_IN_TYPE, now + maxAge, config, now);
}

export async function openSignIn(value: string | undefined, config: Keys, now: number): Promise<SignInAttempt | null> {
  const p = await open(value, SIGN_IN_TYPE, config, now);
  if (!p) return null;
  const { codeVerifier, state, nonce, returnTo, locale } = p;
  if (
    typeof codeVerifier !== "string" ||
    typeof state !== "string" ||
    typeof nonce !== "string" ||
    typeof returnTo !== "string" ||
    (locale !== "en" && locale !== "fr")
  ) {
    return null;
  }
  return { codeVerifier, state, nonce, returnTo, locale };
}

/** Cookie names and attributes. The __Host- and __Secure- prefixes need https. */
export function cookieNames(config: Pick<AuthConfig, "secure">) {
  const base = { httpOnly: true, secure: config.secure, sameSite: "lax" as const };
  return {
    session: {
      name: config.secure ? "__Host-writ-session" : "writ-session",
      // Lax, not Strict: a visitor following a link to /app from an email
      // must arrive signed in.
      options: { ...base, path: "/" },
    },
    signIn: {
      // Sent only to the sign-in routes, and only for SIGN_IN_MAX_AGE_SECONDS
      // (SIGN_UP_MAX_AGE_SECONDS to create an account).
      name: config.secure ? "__Secure-writ-sign-in" : "writ-sign-in",
      options: { ...base, path: "/api/auth", maxAge: SIGN_IN_MAX_AGE_SECONDS },
    },
  };
}

// A short fingerprint of a key, put in the "kid" header so that a cookie
// sealed with a key being rotated out is opened with that key.
function keyId(key: Uint8Array): string {
  return createHash("sha256").update(key).digest("base64url").slice(0, 12);
}

async function seal(payload: JWTPayload, typ: string, expiresAt: number, config: Keys, now: number): Promise<string> {
  const key = config.keys[0];
  if (!key) throw new Error("no session key");
  const value = await new EncryptJWT(payload)
    .setProtectedHeader({ alg: "dir", enc: "A256GCM", typ, kid: keyId(key) })
    .setIssuedAt(now)
    .setExpirationTime(expiresAt)
    .encrypt(key);
  if (value.length > MAX_COOKIE_VALUE_BYTES) throw new CookieTooLargeError(value.length);
  return value;
}

async function open(value: string | undefined, typ: string, config: Keys, now: number): Promise<JWTPayload | null> {
  if (!value) return null;
  try {
    const { kid } = decodeProtectedHeader(value);
    const key = config.keys.find((k) => keyId(k) === kid);
    if (!key) return null;
    const { payload } = await jwtDecrypt(value, key, {
      typ,
      keyManagementAlgorithms: ["dir"],
      contentEncryptionAlgorithms: ["A256GCM"],
      currentDate: new Date(now * 1000),
      requiredClaims: ["exp"],
    });
    return payload;
  } catch {
    return null;
  }
}
