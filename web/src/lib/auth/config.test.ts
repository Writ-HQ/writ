import { randomBytes } from "node:crypto";

import { describe, expect, it } from "vitest";

import { readAuthConfig } from "./config";

const secret = () => randomBytes(32).toString("base64url");

// Fictional hosts only.
const valid = {
  APP_URL: "https://app.example.test",
  OIDC_ISSUER: "https://auth.example.test",
  OIDC_CLIENT_ID: "client-123",
  SESSION_SECRET: secret(),
};

describe("readAuthConfig", () => {
  it("reads a complete configuration", () => {
    const result = readAuthConfig(valid);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.config.appUrl.origin).toBe("https://app.example.test");
    expect(result.config.issuer.href).toBe("https://auth.example.test/");
    expect(result.config.clientId).toBe("client-123");
    expect(result.config.keys).toHaveLength(1);
    expect(result.config.secure).toBe(true);
  });

  it("names every missing setting", () => {
    const result = readAuthConfig({});
    expect(result).toEqual({
      ok: false,
      problems: ["APP_URL is not set", "OIDC_ISSUER is not set", "OIDC_CLIENT_ID is not set", "SESSION_SECRET is not set"],
    });
  });

  it("accepts plain http only for localhost, and then drops Secure", () => {
    const local = readAuthConfig({ ...valid, APP_URL: "http://localhost:3000" });
    expect(local.ok && local.config.secure).toBe(false);
    expect(readAuthConfig({ ...valid, APP_URL: "http://app.example.test" }).ok).toBe(false);
    expect(readAuthConfig({ ...valid, OIDC_ISSUER: "http://auth.example.test" }).ok).toBe(false);
  });

  it("requires a second factor unless SIGNIN_REQUIRE_MFA is false on localhost", () => {
    const on = readAuthConfig(valid);
    expect(on.ok && on.config.requireMfa).toBe(true);
    const local = readAuthConfig({ ...valid, APP_URL: "http://localhost:3000", SIGNIN_REQUIRE_MFA: "false" });
    expect(local.ok && local.config.requireMfa).toBe(false);
    expect(readAuthConfig({ ...valid, SIGNIN_REQUIRE_MFA: "false" })).toEqual({
      ok: false,
      problems: ["SIGNIN_REQUIRE_MFA may be false only when APP_URL is localhost"],
    });
    expect(readAuthConfig({ ...valid, SIGNIN_REQUIRE_MFA: "off" })).toEqual({ ok: false, problems: ["SIGNIN_REQUIRE_MFA must be true or false"] });
  });

  it("wants an origin, not a page, for APP_URL", () => {
    expect(readAuthConfig({ ...valid, APP_URL: "https://app.example.test/en" }).ok).toBe(false);
  });

  it("accepts base64 and base64url keys of 32 bytes, and several for rotation", () => {
    const standard = randomBytes(32).toString("base64");
    const result = readAuthConfig({ ...valid, SESSION_SECRET: `${secret()}, ${standard}` });
    expect(result.ok && result.config.keys).toHaveLength(2);
  });

  it("rejects keys that are short or not base64", () => {
    expect(readAuthConfig({ ...valid, SESSION_SECRET: randomBytes(16).toString("base64url") }).ok).toBe(false);
    expect(readAuthConfig({ ...valid, SESSION_SECRET: "correct horse battery staple" }).ok).toBe(false);
  });

  it("uses the branch URL on a Vercel preview without APP_URL", () => {
    const rest = { ...valid, APP_URL: undefined };
    const preview = readAuthConfig({ ...rest, VERCEL_ENV: "preview", VERCEL_BRANCH_URL: "writ-git-feature-team.vercel.app" });
    expect(preview.ok && preview.config.appUrl.origin).toBe("https://writ-git-feature-team.vercel.app");
    expect(readAuthConfig({ ...rest, VERCEL_ENV: "production", VERCEL_BRANCH_URL: "writ-git-main-team.vercel.app" }).ok).toBe(false);
  });
});
