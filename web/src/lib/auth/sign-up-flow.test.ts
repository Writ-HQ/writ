import { describe, expect, it } from "vitest";

import type { ApiFailure, ApiResult } from "../api/call";
import { signUpPath } from "./paths";
import { TERMS_VERSION } from "../../components/auth/terms-docs";
import { runSignUpStep, type SignUpDeps, type SignUpView } from "./sign-up-flow";

const refused = (code: ApiFailure["code"], status = 400): ApiFailure => ({ ok: false, problem: "failed", status, code });
const rules = { min_length: 8, uppercase: true, lowercase: true, number: true, symbol: true };
const details: SignUpView = { step: "details" };
const code: SignUpView = { step: "code" };
const password: SignUpView = { step: "password", rules };

function harness(answer: ApiResult<unknown>, state?: string) {
  const calls: [string, unknown][] = [];
  const h = { calls, state, deps: undefined as unknown as SignUpDeps };
  h.deps = {
    call: async (operation, body) => {
      calls.push([operation, body]);
      return answer as never;
    },
    state: () => h.state,
    saveState: (next) => (h.state = next),
    clearState: () => (h.state = undefined),
    appUrl: new URL("https://app.example.org"),
  };
  return h;
}

const form = (fields: Record<string, string>) => {
  const f = new FormData();
  for (const [k, v] of Object.entries(fields)) f.set(k, v);
  return f;
};
const start = { intent: "start", authRequest: "V2_1", email: " sam@example.org ", givenName: "Sam", familyName: "Example", locale: "fr", terms: TERMS_VERSION };

describe("runSignUpStep", () => {
  it("asks for a code in the page's language and keeps the state", async () => {
    const h = harness({ ok: true, data: { state: "s1" } });
    expect(await runSignUpStep(h.deps, details, form(start))).toEqual({ step: "code" });
    expect(h.calls).toEqual([
      ["sign-up", { auth_request_id: "V2_1", email: "sam@example.org", given_name: "Sam", family_name: "Example", language: "fr", terms_version: TERMS_VERSION }],
    ]);
    expect(h.state).toBe("s1");
  });

  it("hands on an invitation", async () => {
    const h = harness({ ok: true, data: { state: "s1" } });
    const invitation = "a".repeat(43);
    await runSignUpStep(h.deps, details, form({ ...start, invitation }));
    await runSignUpStep(h.deps, details, form({ ...start, invitation: "nope" }));
    expect(h.calls[0]?.[1]).toHaveProperty("invitation", invitation);
    expect(h.calls[1]?.[1]).not.toHaveProperty("invitation");
  });

  it("calls nothing for a form that is not filled in", async () => {
    const h = harness({ ok: true, data: { state: "s1" } });
    for (const missing of ["email", "givenName", "familyName"]) {
      expect(await runSignUpStep(h.deps, details, form({ ...start, [missing]: " " }))).toEqual({ step: "details", error: "invalid" });
    }
    expect(await runSignUpStep(h.deps, details, form({ ...start, authRequest: "a/b" }))).toEqual({ step: "details", error: "expired" });
    expect(h.calls).toEqual([]);
  });

  it("calls nothing until the terms shown now are agreed to", async () => {
    const h = harness({ ok: true, data: { state: "s1" } });
    for (const terms of ["", "2020-01-01"]) {
      expect(await runSignUpStep(h.deps, details, form({ ...start, terms }))).toEqual({ step: "details", error: "terms" });
    }
    expect(h.calls).toEqual([]);
  });

  it("checks the code, then asks for a password", async () => {
    const h = harness({ ok: true, data: { state: "s2", password_rules: rules } }, "s1");
    expect(await runSignUpStep(h.deps, code, form({ intent: "code", code: "012 345" }))).toEqual(password);
    expect(h.calls).toEqual([["sign-up/code", { state: "s1", code: "012345" }]]);
    expect(h.state).toBe("s2");
    expect(await runSignUpStep(h.deps, code, form({ intent: "code", code: "12" }))).toEqual({ step: "code", error: "wrong_code" });
  });

  it("goes on with the sign-in once the account exists", async () => {
    const h = harness({ ok: true, data: { next: "setup_required", state: "s3", setup_methods: ["passkey"] } }, "s2");
    const view = await runSignUpStep(h.deps, password, form({ intent: "password", password: "Pass-word-1!", again: "Pass-word-1!" }));
    expect(view).toEqual({ step: "signed_up", next: { step: "setup_required", setupMethods: ["passkey"] } });
    expect(h.calls).toEqual([["sign-up/password", { state: "s2", password: "Pass-word-1!" }]]);
    expect(h.state).toBe("s3");
  });

  it("never sends the browser to another site", async () => {
    const h = harness({ ok: true, data: { next: "done", callback_url: "https://elsewhere.example/api/auth/callback?code=1" } }, "s2");
    const view = await runSignUpStep(h.deps, password, form({ intent: "password", password: "p", again: "p" }));
    expect(view.next).toEqual({ step: "email", error: "unavailable" });
  });

  it("refuses passwords that differ without calling", async () => {
    const h = harness({ ok: true, data: {} }, "s2");
    expect(await runSignUpStep(h.deps, password, form({ intent: "password", password: "a", again: "b" }))).toEqual({ ...password, error: "mismatch" });
    expect(h.calls).toEqual([]);
  });

  it.each([
    ["wrong_code", code, { step: "code", error: "wrong_code" }, true],
    ["rate_limited", code, { step: "code", error: "limited" }, true],
    ["password_not_accepted", password, { ...password, error: "not_accepted" }, true],
    ["sign_in_expired", code, { step: "details", error: "expired" }, false],
    ["sign_up_closed", password, { step: "details", error: "closed" }, false],
    ["provider_not_configured", code, { step: "code", error: "not_set_up" }, true],
  ] as const)("words %s", async (answer, prev, want, kept) => {
    const h = harness(refused(answer), "s");
    const fields: Record<string, string> =
      prev === code ? { intent: "code", code: "012345" } : { intent: "password", password: "p", again: "p" };
    expect(await runSignUpStep(h.deps, prev, form(fields))).toEqual(want);
    expect(h.state).toBe(kept ? "s" : undefined);
  });

  it("starts again without a state, or when asked to", async () => {
    const h = harness({ ok: true, data: {} });
    expect(await runSignUpStep(h.deps, code, form({ intent: "code", code: "012345" }))).toEqual({ step: "details", error: "expired" });
    h.state = "s";
    expect(await runSignUpStep(h.deps, code, form({ intent: "restart" }))).toEqual({ step: "details" });
    expect(h.state).toBeUndefined();
    expect(h.calls).toEqual([]);
  });
});

describe("signUpPath", () => {
  it("carries the auth request, and whether sign-up is closed", () => {
    expect(signUpPath("fr", "V2_1", true)).toBe("/fr/signup?authRequest=V2_1");
    expect(signUpPath("en", "V2_1", false)).toBe("/en/signup?authRequest=V2_1&closed=");
  });
});
