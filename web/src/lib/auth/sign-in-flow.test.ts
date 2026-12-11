import { describe, expect, it, vi } from "vitest";

import type { ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { parseCredential, runSignInStep, type SignInFlowDeps } from "./sign-in-flow";

type Step = components["schemas"]["SignInStep"];

function harness(answer: ApiResult<Step>, state?: string) {
  const calls: { operation: string; body: Record<string, unknown> }[] = [];
  const cookie = { value: state };
  const deps: SignInFlowDeps = {
    call: async (operation, body) => {
      calls.push({ operation, body });
      return answer;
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

describe("parseCredential", () => {
  it("takes a JSON object of a sensible size", () => {
    expect(parseCredential('{"id":"c"}')).toEqual({ id: "c" });
    expect(parseCredential("[1]")).toBeUndefined();
    expect(parseCredential("null")).toBeUndefined();
    expect(parseCredential(`{"x":"${"a".repeat(16_400)}"}`)).toBeUndefined();
    expect(parseCredential(null)).toBeUndefined();
  });
});
