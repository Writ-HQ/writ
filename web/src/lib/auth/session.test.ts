import { randomBytes } from "node:crypto";

import { describe, expect, it } from "vitest";

import {
  CookieTooLargeError,
  cookieNames,
  openSession,
  openSignIn,
  SESSION_MAX_AGE_SECONDS,
  sealSession,
  sealSignIn,
  SIGN_IN_MAX_AGE_SECONDS,
  type Session,
  type SignInAttempt,
} from "./session";

const key = () => new Uint8Array(randomBytes(32));
const NOW = 1_800_000_000;

// Fictional values only: these are not real tokens.
const session: Session = {
  sub: "user-123",
  accessToken: "header.payload.signature",
  accessTokenExpiresAt: NOW + 3600,
  refreshToken: "refresh-abc",
  signedInAt: NOW,
};

const attempt: SignInAttempt = {
  codeVerifier: "verifier",
  state: "state",
  nonce: "nonce",
  returnTo: "/fr/app/contacts",
  locale: "fr",
};

describe("session cookie", () => {
  const keys = [key()];

  it("opens what it sealed", async () => {
    const sealed = await sealSession(session, { keys }, NOW);
    expect(await openSession(sealed, { keys }, NOW + 60)).toEqual(session);
  });

  it("keeps a session without a refresh token", async () => {
    const withoutRefresh: Session = { ...session };
    delete withoutRefresh.refreshToken;
    const sealed = await sealSession(withoutRefresh, { keys }, NOW);
    expect(await openSession(sealed, { keys }, NOW)).toEqual(withoutRefresh);
  });

  it("is not readable: the tokens are encrypted", async () => {
    const sealed = await sealSession(session, { keys }, NOW);
    const decoded = sealed
      .split(".")
      .map((part) => Buffer.from(part, "base64url").toString("latin1"))
      .join("");
    expect(decoded).not.toContain(session.accessToken);
    expect(decoded).not.toContain(session.refreshToken);
    expect(decoded).not.toContain(session.sub);
  });

  it("ends SESSION_MAX_AGE_SECONDS after sign-in, however recently it was sealed", async () => {
    const later = NOW + SESSION_MAX_AGE_SECONDS - 10;
    const sealed = await sealSession(session, { keys }, later);
    expect(await openSession(sealed, { keys }, later + 5)).not.toBeNull();
    expect(await openSession(sealed, { keys }, NOW + SESSION_MAX_AGE_SECONDS)).toBeNull();
  });

  it("rejects a cookie sealed with another key", async () => {
    const sealed = await sealSession(session, { keys: [key()] }, NOW);
    expect(await openSession(sealed, { keys }, NOW)).toBeNull();
  });

  it("rejects a changed cookie", async () => {
    const sealed = await sealSession(session, { keys }, NOW);
    const parts = sealed.split(".");
    const ciphertext = Buffer.from(parts[3]!, "base64url");
    ciphertext[0] = ciphertext[0]! ^ 1;
    parts[3] = ciphertext.toString("base64url");
    expect(await openSession(parts.join("."), { keys }, NOW)).toBeNull();
  });

  it("rejects missing and malformed values", async () => {
    expect(await openSession(undefined, { keys }, NOW)).toBeNull();
    expect(await openSession("", { keys }, NOW)).toBeNull();
    expect(await openSession("not-a-jwe", { keys }, NOW)).toBeNull();
  });

  it("opens cookies sealed with a key being rotated out, and seals with the new one", async () => {
    const oldKey = key();
    const newKey = key();
    const before = await sealSession(session, { keys: [oldKey] }, NOW);
    expect(await openSession(before, { keys: [newKey, oldKey] }, NOW)).toEqual(session);

    const after = await sealSession(session, { keys: [newKey, oldKey] }, NOW);
    expect(await openSession(after, { keys: [newKey] }, NOW)).toEqual(session);
    expect(await openSession(after, { keys: [oldKey] }, NOW)).toBeNull();
  });

  it("refuses to write a cookie browsers would drop", async () => {
    const huge = { ...session, accessToken: "x".repeat(4000) };
    await expect(sealSession(huge, { keys }, NOW)).rejects.toBeInstanceOf(CookieTooLargeError);
  });
});

describe("sign-in cookie", () => {
  const keys = [key()];

  it("opens what it sealed, for SIGN_IN_MAX_AGE_SECONDS", async () => {
    const sealed = await sealSignIn(attempt, { keys }, NOW);
    expect(await openSignIn(sealed, { keys }, NOW + SIGN_IN_MAX_AGE_SECONDS - 1)).toEqual(attempt);
    expect(await openSignIn(sealed, { keys }, NOW + SIGN_IN_MAX_AGE_SECONDS)).toBeNull();
  });

  it("cannot be used as a session, nor a session as a sign-in", async () => {
    const signIn = await sealSignIn(attempt, { keys }, NOW);
    const signedIn = await sealSession(session, { keys }, NOW);
    expect(await openSession(signIn, { keys }, NOW)).toBeNull();
    expect(await openSignIn(signedIn, { keys }, NOW)).toBeNull();
  });
});

describe("cookie attributes", () => {
  it("are httpOnly, Secure, SameSite=Lax and host-only over https", () => {
    const { session, signIn } = cookieNames({ secure: true });
    expect(session.name).toBe("__Host-writ-session");
    expect(session.options).toEqual({ httpOnly: true, secure: true, sameSite: "lax", path: "/" });
    expect(signIn.name).toBe("__Secure-writ-sign-in");
    expect(signIn.options).toMatchObject({ httpOnly: true, secure: true, sameSite: "lax", path: "/api/auth" });
  });

  it("drop Secure and the prefixes on http://localhost, where browsers differ", () => {
    const { session, signIn } = cookieNames({ secure: false });
    expect(session.name).toBe("writ-session");
    expect(session.options.secure).toBe(false);
    expect(session.options.httpOnly).toBe(true);
    expect(signIn.name).toBe("writ-sign-in");
  });
});
