import { describe, expect, it } from "vitest";

import type { ApiFailure, ApiResult } from "../api/call";
import { resetToken, runForgotPassword, runResetPassword, type ResetDeps, type ResetView } from "./reset-flow";

const refused = (code: ApiFailure["code"], status = 400): ApiFailure => ({ ok: false, problem: "failed", status, code });
const rules = { min_length: 8, uppercase: true, lowercase: true, number: true, symbol: true };
const choose: ResetView = { step: "choose", rules };

function harness(answer: ApiResult<unknown> = { ok: true, data: undefined }) {
  const calls: [string, unknown][] = [];
  const deps: ResetDeps = {
    call: async (operation, body) => {
      calls.push([operation, body]);
      return answer as never;
    },
  };
  return { deps, calls };
}

const form = (fields: Record<string, string>) => {
  const f = new FormData();
  for (const [k, v] of Object.entries(fields)) f.set(k, v);
  return f;
};

describe("runForgotPassword", () => {
  it("asks for the link in the page's language", async () => {
    const h = harness();
    expect(await runForgotPassword(h.deps, form({ email: " sam@example.org ", locale: "fr" }))).toEqual({ step: "sent" });
    expect(h.calls).toEqual([["forgot-password", { login_name: "sam@example.org", language: "fr" }]]);
  });

  it("uses English for a locale that is not Writ's", async () => {
    const h = harness();
    await runForgotPassword(h.deps, form({ email: "sam@example.org", locale: "xx" }));
    expect(h.calls[0]![1]).toMatchObject({ language: "en" });
  });

  it("does not call for no address, and words refusals", async () => {
    const h = harness();
    expect(await runForgotPassword(h.deps, form({ email: " " }))).toEqual({ step: "ask", error: "invalid" });
    expect(h.calls).toEqual([]);
    const ask = (failure: ApiFailure) => runForgotPassword(harness(failure).deps, form({ email: "sam@example.org" }));
    expect(await ask(refused("rate_limited", 429))).toEqual({ step: "ask", error: "limited" });
    expect(await ask(refused("provider_not_configured", 503))).toEqual({ step: "ask", error: "not_set_up" });
    expect(await ask({ ok: false, problem: "unavailable" })).toEqual({ step: "ask", error: "unavailable" });
  });
});

describe("runResetPassword", () => {
  it("checks the link for what the password must have", async () => {
    const h = harness({ ok: true, data: rules });
    expect(await runResetPassword(h.deps, { step: "checking" }, form({ intent: "check", token: "tok-1" }))).toEqual(choose);
    expect(h.calls).toEqual([["reset-password/check", { token: "tok-1" }]]);
  });

  it("sets the password", async () => {
    const h = harness();
    const view = await runResetPassword(h.deps, choose, form({ intent: "set", token: "tok-1", password: "Fictional-1!", again: "Fictional-1!", locale: "fr" }));
    expect(view).toEqual({ step: "done" });
    expect(h.calls).toEqual([["reset-password", { token: "tok-1", password: "Fictional-1!", language: "fr" }]]);
  });

  it("does not call for two passwords that differ, or no link", async () => {
    const h = harness();
    expect(await runResetPassword(h.deps, choose, form({ intent: "set", token: "tok-1", password: "Fictional-1!", again: "Fictional-2!" }))).toEqual({ ...choose, error: "mismatch" });
    expect(await runResetPassword(h.deps, choose, form({ intent: "set", token: "", password: "Fictional-1!", again: "Fictional-1!" }))).toEqual({ step: "expired" });
    expect(h.calls).toEqual([]);
  });

  it("lets the person try another password, but not another link", async () => {
    const set = form({ intent: "set", token: "tok-1", password: "short", again: "short" });
    expect(await runResetPassword(harness(refused("password_not_accepted", 422)).deps, choose, set)).toEqual({ ...choose, error: "not_accepted" });
    expect(await runResetPassword(harness(refused("sign_in_expired")).deps, choose, set)).toEqual({ step: "expired" });
  });
});

describe("resetToken", () => {
  it("reads a link's fragment", () => {
    expect(resetToken("#AZ-_09")).toBe("AZ-_09");
    expect(resetToken("")).toBe("");
    expect(resetToken("#a/b?c")).toBe("");
  });
});
