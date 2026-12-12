import { describe, expect, it, vi } from "vitest";

import type { ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { TERMS_VERSION } from "../../components/auth/terms-docs";
import { parseCredential, runSignInStep, type SignInFlowDeps } from "./sign-in-flow";

type Step = components["schemas"]["SignInStep"];
type Setup = components["schemas"]["SignInSetup"];

type Started = components["schemas"]["SignInProviderStarted"];

function harness(answer: ApiResult<Step>, state?: string, setup?: ApiResult<Setup>, provider?: ApiResult<Started>) {
  const calls: { operation: string; body: Record<string, unknown> }[] = [];
  const cookie = { value: state };
  const deps: SignInFlowDeps = {
    call: async (operation, body) => {
      calls.push({ operation, body });
      return answer;
    },
    callSetup: async (body) => {
      calls.push({ operation: "setup", body });
      return setup ?? { ok: false, problem: "unavailable" };
    },
    callProvider: async (body) => {
      calls.push({ operation: "provider", body });
      return provider ?? { ok: false, problem: "unavailable" };
    },
    state: () => cookie.value,
    saveState: (s) => (cookie.value = s),
    clearState: () => (cookie.value = undefined),
    appUrl: new URL("https://app.example.org"),
  };
  return { deps, calls, cookie };
}

const form = (fields: Record<string, string>) => {
  const f = new FormData();
  for (const [k, v] of Object.entries(fields)) f.set(k, v);
  return f;
};

describe("runSignInStep", () => {
  it("starts with the auth request and the email, and keeps the state", async () => {
    const h = harness({ ok: true, data: { next: "password", state: "sealed-1" } });
    const view = await runSignInStep(h.deps, { step: "email" }, form({ intent: "start", authRequest: "V2_123", email: " pat@example.org " }));
    expect(view).toEqual({ step: "password" });
    expect(h.calls).toEqual([{ operation: "start", body: { auth_request_id: "V2_123", login_name: "pat@example.org" } }]);
    expect(h.cookie.value).toBe("sealed-1");
  });

  it("passes the passkey options and whether a password may be used", async () => {
    const h = harness({ ok: true, data: { next: "passkey", state: "s", password_allowed: true, webauthn_options: { publicKey: {} } } });
    const view = await runSignInStep(h.deps, { step: "email" }, form({ intent: "start", authRequest: "V2_1", email: "a@example.org" }));
    expect(view).toEqual({ step: "passkey", passwordAllowed: true, webauthn: { publicKey: {} } });
  });

  it("sends each later step with the state from the cookie", async () => {
    const h = harness({ ok: true, data: { next: "code", state: "sealed-2" } }, "sealed-1");
    await runSignInStep(h.deps, { step: "password" }, form({ intent: "password", password: "Fictional-1!" }));
    expect(h.calls[0]).toEqual({ operation: "password", body: { state: "sealed-1", password: "Fictional-1!" } });
    expect(h.cookie.value).toBe("sealed-2");
    await runSignInStep(h.deps, { step: "code" }, form({ intent: "code", code: "123 456" }));
    expect(h.calls[1]).toEqual({ operation: "code", body: { state: "sealed-2", code: "123456" } });
    await runSignInStep(h.deps, { step: "passkey" }, form({ intent: "passkey", credential: '{"id":"c"}' }));
    expect(h.calls[2]).toEqual({ operation: "passkey", body: { state: "sealed-2", credential: { id: "c" } } });
  });

  it("hands the browser this site's callback when done, and forgets the state", async () => {
    const callback = "https://app.example.org/api/auth/callback?code=c&state=s";
    const h = harness({ ok: true, data: { next: "done", callback_url: callback } }, "sealed");
    expect(await runSignInStep(h.deps, { step: "code" }, form({ intent: "code", code: "123456" }))).toEqual({ step: "done", callbackUrl: callback });
    expect(h.cookie.value).toBeUndefined();
  });

  it("never sends the browser anywhere else", async () => {
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    for (const url of ["https://elsewhere.example.net/api/auth/callback?code=c", "https://app.example.org/api/auth/callbackx?code=c", ""]) {
      const h = harness({ ok: true, data: { next: "done", callback_url: url } }, "sealed");
      expect(await runSignInStep(h.deps, { step: "code" }, form({ intent: "code", code: "1" }))).toEqual({ step: "email", error: "unavailable" });
    }
    error.mockRestore();
  });

  it("keeps the step and says what was wrong", async () => {
    const h = harness({ ok: false, problem: "failed", status: 400, code: "sign_in_failed" }, "sealed");
    expect(await runSignInStep(h.deps, { step: "password" }, form({ intent: "password", password: "x" }))).toEqual({ step: "password", error: "failed" });
    expect(h.cookie.value).toBe("sealed");
  });

  it("starts again when the sign-in has expired, and forgets a locked one", async () => {
    const expired = harness({ ok: false, problem: "failed", status: 400, code: "sign_in_expired" }, "sealed");
    expect(await runSignInStep(expired.deps, { step: "code" }, form({ intent: "code", code: "1" }))).toEqual({ step: "email", error: "expired" });
    expect(expired.cookie.value).toBeUndefined();
    const locked = harness({ ok: false, problem: "failed", status: 403, code: "sign_in_locked" }, "sealed");
    expect(await runSignInStep(locked.deps, { step: "password" }, form({ intent: "password", password: "x" }))).toEqual({ step: "password", error: "locked" });
    expect(locked.cookie.value).toBeUndefined();
  });

  it("refuses without calling the API when it cannot go on", async () => {
    const h = harness({ ok: true, data: { next: "done" } });
    expect(await runSignInStep(h.deps, { step: "password" }, form({ intent: "password", password: "x" }))).toEqual({ step: "email", error: "expired" });
    expect(await runSignInStep(h.deps, { step: "email" }, form({ intent: "start", authRequest: "bad/id", email: "a@example.org" }))).toEqual({ step: "email", error: "expired" });
    expect(await runSignInStep(h.deps, { step: "email" }, form({ intent: "start", authRequest: "V2_1", email: "" }))).toEqual({ step: "email", error: "invalid" });
    const withState = harness({ ok: true, data: { next: "done" } }, "sealed");
    expect(await runSignInStep(withState.deps, { step: "passkey" }, form({ intent: "passkey", credential: "not json" }))).toEqual({ step: "passkey", error: "failed" });
    expect(await runSignInStep(withState.deps, { step: "code" }, form({ intent: "other" }))).toEqual({ step: "code", error: "invalid" });
    expect(h.calls).toHaveLength(0);
    expect(withState.calls).toHaveLength(0);
  });
});

describe("adding a second step", () => {
  const methods = ["passkey", "authenticator_app", "security_key"] as const;

  it("offers the methods the API allows, or none", async () => {
    const h = harness({ ok: true, data: { next: "setup_required", state: "s1", setup_methods: [...methods] } }, "s0");
    const view = await runSignInStep(h.deps, { step: "password" }, form({ intent: "password", password: "Fictional-1!" }));
    expect(view).toEqual({ step: "setup_required", setupMethods: [...methods] });
    expect(h.cookie.value).toBe("s1");
    const none = harness({ ok: true, data: { next: "setup_required" } }, "s0");
    expect(await runSignInStep(none.deps, { step: "password" }, form({ intent: "password", password: "x" }))).toEqual({
      step: "setup_required",
      setupMethods: [],
    });
    expect(none.cookie.value).toBeUndefined();
  });

  it("shows an authenticator app's QR code and key, drawn here", async () => {
    const uri = "otpauth://totp/Writ:pat@example.org?secret=FICTIONALSECRET&issuer=Writ";
    const h = harness({ ok: false, problem: "unavailable" }, "s1", {
      ok: true,
      data: { state: "s2", method: "authenticator_app", totp_uri: uri, totp_secret: "FICTIONALSECRET" },
    });
    const view = await runSignInStep(h.deps, { step: "setup_required", setupMethods: [...methods] }, form({ intent: "setup", method: "authenticator_app" }));
    expect(h.calls).toEqual([{ operation: "setup", body: { state: "s1", method: "authenticator_app" } }]);
    expect(h.cookie.value).toBe("s2");
    expect(view.step).toBe("setup");
    expect(view.setupMethods).toEqual([...methods]);
    expect(view.setup?.secret).toBe("FICTIONALSECRET");
    const svg = Buffer.from(view.setup!.qr!.replace("data:image/svg+xml;base64,", ""), "base64").toString();
    expect(svg).toMatch(/^<svg/);
  });

  it("passes a passkey's creation options to the browser", async () => {
    const h = harness({ ok: false, problem: "unavailable" }, "s1", {
      ok: true,
      data: { state: "s2", method: "passkey", webauthn_creation_options: { publicKey: { challenge: "AQ" } } },
    });
    const view = await runSignInStep(h.deps, { step: "setup_required", setupMethods: ["passkey"] }, form({ intent: "setup", method: "passkey" }));
    expect(view).toEqual({ step: "setup", setupMethods: ["passkey"], setup: { method: "passkey", creation: { publicKey: { challenge: "AQ" } } } });
  });

  it("refuses a method it does not know, and keeps the step on a refusal", async () => {
    const h = harness({ ok: false, problem: "unavailable" }, "s1", { ok: false, problem: "failed", status: 422, code: "validation_failed" });
    const prev = { step: "setup_required" as const, setupMethods: [...methods] };
    expect(await runSignInStep(h.deps, prev, form({ intent: "setup", method: "sms" }))).toEqual({ ...prev, error: "invalid" });
    expect(h.calls).toEqual([]);
    expect(await runSignInStep(h.deps, prev, form({ intent: "setup", method: "passkey" }))).toEqual({ ...prev, error: "invalid" });
  });

  it("finishes with the app's first code, or the new credential", async () => {
    const callback = "https://app.example.org/api/auth/callback?code=c&state=s";
    const h = harness({ ok: true, data: { next: "done", callback_url: callback } }, "s2");
    const app = { step: "setup" as const, setup: { method: "authenticator_app" as const, qr: "data:", secret: "K" } };
    expect(await runSignInStep(h.deps, app, form({ intent: "setup_finish", code: "246 810" }))).toEqual({ step: "done", callbackUrl: callback });
    expect(h.calls[0]).toEqual({ operation: "setup/finish", body: { state: "s2", code: "246810" } });

    const k = harness({ ok: true, data: { next: "passkey", state: "s3", webauthn_options: { publicKey: {} } } }, "s2");
    const key = { step: "setup" as const, setup: { method: "passkey" as const, creation: {} } };
    expect(await runSignInStep(k.deps, key, form({ intent: "setup_finish", credential: '{"id":"c"}' }))).toEqual({
      step: "passkey",
      passwordAllowed: false,
      webauthn: { publicKey: {} },
    });
    expect(k.calls[0]).toEqual({ operation: "setup/finish", body: { state: "s2", credential: { id: "c" } } });
    expect(await runSignInStep(k.deps, key, form({ intent: "setup_finish", credential: "not json" }))).toEqual({ ...key, error: "failed" });
  });

  it("keeps the QR code on a wrong first code", async () => {
    const h = harness({ ok: false, problem: "failed", status: 400, code: "wrong_code" }, "s2");
    const app = { step: "setup" as const, setup: { method: "authenticator_app" as const, qr: "data:", secret: "K" } };
    expect(await runSignInStep(h.deps, app, form({ intent: "setup_finish", code: "000000" }))).toEqual({ ...app, error: "wrong_code" });
  });
});

describe("parseCredential", () => {
  it("takes a JSON object of a sensible size", () => {
    expect(parseCredential('{"id":"c"}')).toEqual({ id: "c" });
    expect(parseCredential("[1]")).toBeUndefined();
    expect(parseCredential("null")).toBeUndefined();
    expect(parseCredential(`{"x":"${"a".repeat(16_400)}"}`)).toBeUndefined();
    expect(parseCredential(null)).toBeUndefined();
  });
});

describe("signing in with a provider", () => {
  const identity = { provider: "google" as const, email: "robin@example.org", givenName: "Robin", familyName: "", signUpOpen: true };
  const unlinked = { step: "provider_unlinked" as const, identity };

  it("sends the browser to the provider, keeping the state", async () => {
    const h = harness({ ok: false, problem: "unavailable" }, undefined, undefined, { ok: true, data: { state: "s1", url: "https://provider.example.org/x" } });
    const fields = { intent: "provider", authRequest: "V2_1", provider: "google", locale: "fr" };
    expect(await runSignInStep(h.deps, { step: "email" }, form(fields))).toEqual({ step: "done", callbackUrl: "https://provider.example.org/x" });
    expect(h.calls).toEqual([{ operation: "provider", body: { auth_request_id: "V2_1", provider: "google", language: "fr" } }]);
    expect(h.cookie.value).toBe("s1");
    expect(await runSignInStep(h.deps, { step: "email" }, form({ ...fields, provider: "myspace" }))).toEqual({ step: "email", error: "invalid" });
    expect(await runSignInStep(h.deps, { step: "email" }, form({ ...fields, authRequest: "a/b" }))).toEqual({ step: "email", error: "expired" });
    expect(h.calls).toHaveLength(1);
  });

  it("hands the API what the provider answered", async () => {
    const h = harness(
      { ok: true, data: { next: "provider_unlinked", state: "s2", provider: { provider: "google", email: "robin@example.org", given_name: "Robin", sign_up_open: true } } },
      "s1",
    );
    const back = form({ intent: "provider_finish", attempt: "a", id: "1", token: "t" });
    expect(await runSignInStep(h.deps, { step: "provider" }, back)).toEqual(unlinked);
    expect(h.calls).toEqual([{ operation: "provider/finish", body: { state: "s1", attempt: "a", intent_id: "1", intent_token: "t" } }]);
    expect(h.cookie.value).toBe("s2");
  });

  it("does nothing in a browser that did not start it", async () => {
    const h = harness({ ok: true, data: { next: "done" } });
    expect(await runSignInStep(h.deps, { step: "provider" }, form({ intent: "provider_finish", attempt: "a", id: "1", token: "t" }))).toEqual({ step: "email", error: "expired" });
    expect(h.calls).toEqual([]);
  });

  it("connects it by logging in with the state", async () => {
    const h = harness({ ok: true, data: { next: "password", state: "s3" } }, "s2");
    const start = { intent: "start", authRequest: "V2_1", email: "robin@example.org" };
    await runSignInStep(h.deps, unlinked, form({ ...start, connect: "1" }));
    expect(h.calls[0]?.body).toEqual({ auth_request_id: "V2_1", login_name: "robin@example.org", state: "s2" });
    await runSignInStep(h.deps, unlinked, form(start));
    expect(h.calls[1]?.body).not.toHaveProperty("state");
  });

  it("creates an account, with an emailed code when the API asks for one", async () => {
    const h = harness({ ok: true, data: { next: "email_code", state: "s3" } }, "s2");
    const who = { intent: "provider_sign_up", email: " robin@example.org ", givenName: "Robin", familyName: "Example", locale: "fr", terms: TERMS_VERSION };
    const view = await runSignInStep(h.deps, unlinked, form(who));
    expect(view).toEqual({ step: "email_code", identity });
    expect(h.calls).toEqual([
      { operation: "provider/sign-up", body: { state: "s2", email: "robin@example.org", given_name: "Robin", family_name: "Example", language: "fr", terms_version: TERMS_VERSION } },
    ]);
    expect(await runSignInStep(h.deps, unlinked, form({ ...who, familyName: " " }))).toEqual({ ...unlinked, error: "invalid" });
    expect(await runSignInStep(h.deps, view, form({ intent: "email_code", code: "12" }))).toEqual({ ...view, error: "wrong_code" });
    await runSignInStep(h.deps, view, form({ intent: "email_code", code: "012 345" }));
    expect(h.calls[1]).toEqual({ operation: "provider/sign-up/code", body: { state: "s3", code: "012345" } });
  });

  it("creates nothing until the terms shown now are agreed to", async () => {
    const h = harness({ ok: true, data: { next: "email_code", state: "s3" } }, "s2");
    const who = { intent: "provider_sign_up", email: "robin@example.org", givenName: "Robin", familyName: "Example" };
    for (const terms of ["", "2020-01-01"]) {
      expect(await runSignInStep(h.deps, unlinked, form({ ...who, terms }))).toEqual({ ...unlinked, error: "terms" });
    }
    expect(h.calls).toEqual([]);
  });

  it("hands on an invitation when creating one", async () => {
    const h = harness({ ok: true, data: { next: "email_code", state: "s3" } }, "s2");
    const invitation = "a".repeat(43);
    await runSignInStep(h.deps, unlinked, form({ intent: "provider_sign_up", email: "robin@example.org", givenName: "Robin", familyName: "Example", terms: TERMS_VERSION, invitation }));
    expect(h.calls[0]?.body).toHaveProperty("invitation", invitation);
  });

  it.each([
    ["account_exists", 409, "account_exists"],
    ["sign_up_closed", 403, "closed"],
  ] as const)("says why an account was refused: %s", async (code, status, error) => {
    const h = harness({ ok: false, problem: "failed", status, code }, "s2");
    const who = { intent: "provider_sign_up", email: "robin@example.org", givenName: "Robin", familyName: "Example", terms: TERMS_VERSION };
    expect(await runSignInStep(h.deps, unlinked, form(who))).toEqual({ ...unlinked, error });
    expect(h.cookie.value).toBe("s2");
  });
});
