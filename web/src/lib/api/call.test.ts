import { beforeEach, describe, expect, it, vi } from "vitest";

import { callApi, FRESH_SIGN_IN_SECONDS, nextStep, RETRY_DELAYS_MS, type Attempt } from "./call";

// Fictional values only.
const user = { id: "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f", email: "sam.example@example.test", display_name: "Sam Example", locale: "en" as const, platform_admin: false, can_create_workspace: false, workspace_kinds: [] };

const ok = () => ({ data: user, response: new Response(null, { status: 200 }) });
const fail = (status: number, code?: string) => ({
  error: code ? { code, message: "English text, never shown", request_id: "req-1" } : undefined,
  response: new Response(null, { status }),
});

const sleep = vi.fn((ms: number) => {
  void ms;
  return Promise.resolve();
});

beforeEach(() => {
  sleep.mockClear();
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.spyOn(console, "error").mockImplementation(() => {});
});

describe("callApi", () => {
  it("returns the data of a successful response", async () => {
    expect(await callApi(async () => ok(), { sleep })).toEqual({ ok: true, data: user });
  });

  it.each([
    ["unauthenticated", "unauthenticated"],
    ["mfa_required", "mfa_required"],
    ["session_ended", "session_ended"],
    ["account_disabled", "account_disabled"],
    [undefined, "unauthenticated"],
  ])("reads a 401 with code %s as %s", async (code, problem) => {
    const result = await callApi(async () => fail(401, code), { sleep });
    expect(result).toMatchObject({ ok: false, problem, status: 401 });
    expect(sleep).not.toHaveBeenCalled();
  });

  it("keeps the request ID, so the failure can be found in the API's log", async () => {
    expect(await callApi(async () => fail(401, "unauthenticated"), { sleep })).toMatchObject({ requestId: "req-1" });
  });

  it("keeps the error's code and field details, for forms to show", async () => {
    const details = [{ field: "email", code: "invalid", message: "English text, never shown" }];
    const attempt: Attempt<typeof user> = async () => ({
      error: { code: "validation_failed", message: "English text, never shown", request_id: "req-2", details },
      response: new Response(null, { status: 422 }),
    });
    expect(await callApi(attempt, { sleep })).toEqual({
      ok: false,
      problem: "failed",
      status: 422,
      requestId: "req-2",
      code: "validation_failed",
      details,
    });
  });

  it("does not retry a 503 saying a provider is not set up, and passes its code on", async () => {
    const attempt = vi.fn<Attempt<typeof user>>().mockResolvedValue(fail(503, "provider_not_configured"));
    expect(await callApi(attempt, { sleep })).toMatchObject({ ok: false, problem: "failed", status: 503, code: "provider_not_configured" });
    expect(attempt).toHaveBeenCalledTimes(1);
  });

  it("retries a 503, which the API did not process, then succeeds", async () => {
    const attempt = vi.fn<Attempt<typeof user>>().mockResolvedValueOnce(fail(503, "service_unavailable")).mockResolvedValueOnce(ok());
    expect(await callApi(attempt, { sleep })).toEqual({ ok: true, data: user });
    expect(attempt).toHaveBeenCalledTimes(2);
    expect(sleep).toHaveBeenCalledWith(RETRY_DELAYS_MS[0]);
  });

  it("gives up after the retries and reports the API unavailable, not signed out", async () => {
    const attempt = vi.fn<Attempt<typeof user>>().mockResolvedValue(fail(503, "service_unavailable"));
    expect(await callApi(attempt, { sleep })).toMatchObject({ ok: false, problem: "unavailable", status: 503 });
    expect(attempt).toHaveBeenCalledTimes(RETRY_DELAYS_MS.length + 1);
  });

  it("retries a refused connection", async () => {
    const attempt = vi.fn<Attempt<typeof user>>().mockRejectedValueOnce(new TypeError("fetch failed")).mockResolvedValueOnce(ok());
    expect(await callApi(attempt, { sleep })).toEqual({ ok: true, data: user });
  });

  it("does not retry a timeout, which may have been processed", async () => {
    const attempt = vi.fn<Attempt<typeof user>>().mockRejectedValue(new DOMException("timed out", "TimeoutError"));
    expect(await callApi(attempt, { sleep })).toEqual({ ok: false, problem: "unavailable" });
    expect(attempt).toHaveBeenCalledTimes(1);
  });

  it.each([
    [500, "internal_error", "failed"],
    [404, "not_found", "failed"],
    [502, undefined, "unavailable"],
    [504, undefined, "unavailable"],
  ])("reads %s as %s", async (status, code, problem) => {
    const attempt = vi.fn<Attempt<typeof user>>().mockResolvedValue(fail(status, code));
    expect(await callApi(attempt, { sleep })).toMatchObject({ ok: false, problem });
    expect(attempt).toHaveBeenCalledTimes(1);
  });
});

describe("nextStep", () => {
  const now = 1_800_000_000;
  const longAgo = now - 3600;
  const justNow = now - 10;

  it("sends an unauthenticated user to sign in again", () => {
    expect(nextStep("unauthenticated", longAgo, now)).toEqual({ kind: "sign-in" });
  });

  it("asks for credentials again when a second factor is required", () => {
    expect(nextStep("mfa_required", longAgo, now)).toEqual({ kind: "sign-in", prompt: "login" });
    // A password reset ended the login: a fresh sign-in, not a silent one.
    expect(nextStep("session_ended", longAgo, now)).toEqual({ kind: "sign-in", prompt: "login" });
  });

  it("does not send a user back to sign in straight after signing in, which would loop", () => {
    expect(nextStep("unauthenticated", justNow, now)).toEqual({ kind: "page", problem: "rejected" });
    expect(nextStep("mfa_required", justNow, now)).toEqual({ kind: "page", problem: "rejected" });
    expect(nextStep("unauthenticated", now - FRESH_SIGN_IN_SECONDS, now)).toEqual({ kind: "sign-in" });
  });

  it("tells a disabled user so: signing in again does not help", () => {
    expect(nextStep("account_disabled", longAgo, now)).toEqual({ kind: "page", problem: "disabled" });
  });

  it("keeps the user signed in when the API is unavailable or fails", () => {
    expect(nextStep("unavailable", longAgo, now)).toEqual({ kind: "page", problem: "unavailable" });
    expect(nextStep("failed", longAgo, now)).toEqual({ kind: "page", problem: "unavailable" });
  });

  it("says the site is not set up without API_URL", () => {
    expect(nextStep("not_configured", longAgo, now)).toEqual({ kind: "page", problem: "not-set-up" });
  });
});
