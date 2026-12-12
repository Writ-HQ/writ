import { describe, expect, it } from "vitest";

import type { ApiFailure } from "../api/call";
import { runMethodsStep, type MethodsDeps, type MethodsView, type StateKind } from "./methods-flow";
import { keyDay } from "./sign-in-steps";

const refused = (code: ApiFailure["code"], status = 400): ApiFailure => ({ ok: false, problem: "failed", status, code });

function harness(overrides: Partial<MethodsDeps> = {}, cookies: Partial<Record<StateKind, string>> = {}) {
  const calls: [string, unknown][] = [];
  const deps: MethodsDeps = {
    confirm: async () => ({ ok: true, data: { next: "done", state: "ok-1" } }),
    add: async () => ({ ok: true, data: { state: "adding-1", method: "passkey", webauthn_creation_options: { publicKey: {} } } }),
    finish: async () => ({ ok: true, data: undefined }),
    remove: async () => ({ ok: true, data: undefined }),
    startEmail: async () => ({ ok: true, data: { state: "email-1" } }),
    finishEmail: async () => ({ ok: true, data: undefined }),
    suspend: async () => ({ ok: true, data: undefined }),
    account: async () => ({ ok: true, data: undefined }),
    state: (kind) => cookies[kind],
    saveState: (kind, state) => {
      cookies[kind] = state;
    },
    clearState: (kind) => {
      delete cookies[kind];
    },
    ...overrides,
  };
  // Each call is kept, whichever answer it gives.
  const spied: MethodsDeps = {
    ...deps,
    confirm: (b) => (calls.push(["confirm", b]), deps.confirm(b)),
    add: (b) => (calls.push(["add", b]), deps.add(b)),
    finish: (b) => (calls.push(["finish", b]), deps.finish(b)),
    remove: (b) => (calls.push(["remove", b]), deps.remove(b)),
    startEmail: (b) => (calls.push(["startEmail", b]), deps.startEmail(b)),
    finishEmail: (b) => (calls.push(["finishEmail", b]), deps.finishEmail(b)),
    suspend: (w, on, b) => (calls.push(["suspend", { w, on, ...b }]), deps.suspend(w, on, b)),
    account: (a, action, b) => (calls.push([action, { a, ...b }]), deps.account(a, action, b)),
  };
  return { deps: spied, calls, cookies };
}

const form = (fields: Record<string, string>) => {
  const f = new FormData();
  for (const [k, v] of Object.entries(fields)) f.set(k, v);
  return f;
};
const idle: MethodsView = { step: "idle" };
const removeKey = { intent: "want", action: "remove", method: "security_key", id: "k-1" };
const wanted = { action: "remove" as const, method: "security_key" as const, id: "k-1" };

describe("runMethodsStep", () => {
  it("asks who the person is, then makes the change they asked for", async () => {
    const h = harness({ confirm: async () => ({ ok: true, data: { next: "password", state: "c-1" } }) });
    const view = await runMethodsStep(h.deps, idle, form(removeKey));
    expect(view).toEqual({ step: "password", wanted });
    expect(h.calls).toEqual([["confirm", {}]]);
    expect(h.cookies).toEqual({ confirming: "c-1" });

    const next = harness({}, h.cookies);
    expect(await runMethodsStep(next.deps, view, form({ intent: "password", password: "Fictional-1!" }))).toEqual({ step: "idle", done: "removed" });
    expect(next.calls).toEqual([
      ["confirm", { state: "c-1", password: "Fictional-1!" }],
      ["remove", { state: "ok-1", method: "security_key", id: "k-1" }],
    ]);
    expect(next.cookies).toEqual({ confirmed: "ok-1" });
  });

  it("disconnects a provider's account, and adds none", async () => {
    const h = harness({}, { confirmed: "ok-0" });
    expect(await runMethodsStep(h.deps, idle, form({ intent: "want", action: "remove", method: "provider", id: "7/g-1" }))).toEqual({ step: "idle", done: "removed" });
    expect(h.calls).toEqual([["remove", { state: "ok-0", method: "provider", id: "7/g-1" }]]);
    await runMethodsStep(h.deps, idle, form({ intent: "want", action: "add", method: "provider" }));
    expect(h.calls).toHaveLength(1);
  });

  it("does not ask again while confirmed, and asks once that has run out", async () => {
    const h = harness({}, { confirmed: "ok-0" });
    expect(await runMethodsStep(h.deps, idle, form(removeKey))).toEqual({ step: "idle", done: "removed" });
    expect(h.calls.map(([name]) => name)).toEqual(["remove"]);

    const old = harness(
      { remove: async () => refused("sign_in_expired"), confirm: async () => ({ ok: true, data: { next: "passkey", state: "c-1", password_allowed: true, webauthn_options: {} } }) },
      { confirmed: "ok-0" },
    );
    expect(await runMethodsStep(old.deps, idle, form(removeKey))).toEqual({ step: "passkey", wanted, passwordAllowed: true, webauthn: {} });
    expect(old.cookies).toEqual({ confirming: "c-1" });
  });

  it("does not ask for ever when the API will not take what it just gave", async () => {
    const h = harness({ remove: async () => refused("sign_in_expired") }, { confirming: "c-1" });
    expect(await runMethodsStep(h.deps, { step: "password", wanted }, form({ intent: "password", password: "x" }))).toEqual({ step: "idle", error: "expired" });
    expect(h.calls.map(([name]) => name)).toEqual(["confirm", "remove"]);
  });

  it("keeps the step on a wrong answer, and what they wanted", async () => {
    const prev: MethodsView = { step: "password", wanted };
    const h = harness({ confirm: async () => refused("sign_in_failed") }, { confirming: "c-1" });
    expect(await runMethodsStep(h.deps, prev, form({ intent: "password", password: "x" }))).toEqual({ ...prev, error: "confirm_failed" });
    const locked = harness({ confirm: async () => refused("sign_in_locked", 403) }, { confirming: "c-1" });
    expect(await runMethodsStep(locked.deps, prev, form({ intent: "password", password: "x" }))).toEqual({ step: "idle", error: "locked" });
    expect(locked.cookies).toEqual({});
  });

  it("adds a passkey", async () => {
    const h = harness({}, { confirmed: "ok-0" });
    const view = await runMethodsStep(h.deps, idle, form({ intent: "want", action: "add", method: "passkey" }));
    expect(view).toEqual({ step: "setup", wanted: { action: "add", method: "passkey" }, setup: { method: "passkey", creation: { publicKey: {} } } });
    expect(h.cookies).toEqual({ confirmed: "adding-1" });
    expect(await runMethodsStep(h.deps, view, form({ intent: "setup_finish", credential: "{}x" }))).toEqual({ ...view, error: "confirm_failed" });
    expect(await runMethodsStep(h.deps, view, form({ intent: "setup_finish", credential: '{"id":"c"}' }))).toEqual({ step: "idle", done: "added" });
    expect(h.calls.at(-1)).toEqual(["finish", { state: "adding-1", credential: { id: "c" } }]);
  });

  it("keeps an app's QR code on a wrong first code", async () => {
    const prev: MethodsView = { step: "setup", setup: { method: "authenticator_app", qr: "data:", secret: "K" } };
    const h = harness({ finish: async () => refused("wrong_code") }, { confirmed: "adding-1" });
    expect(await runMethodsStep(h.deps, prev, form({ intent: "setup_finish", code: "123 456" }))).toEqual({ ...prev, error: "wrong_code" });
    expect(h.calls).toEqual([["finish", { state: "adding-1", code: "123456" }]]);
  });

  it("says why the last way in stays", async () => {
    const h = harness({ remove: async () => refused("last_sign_in_method", 409) }, { confirmed: "ok-0" });
    expect(await runMethodsStep(h.deps, idle, form(removeKey))).toEqual({ step: "idle", error: "last" });
  });

  it("refuses what it does not know without calling the API", async () => {
    const h = harness();
    expect(await runMethodsStep(h.deps, idle, form({ intent: "want", action: "add", method: "sms" }))).toEqual({ step: "idle", error: "invalid" });
    expect(await runMethodsStep(h.deps, idle, form({ intent: "password", password: "x" }))).toEqual({ step: "idle", error: "expired" });
    expect(h.calls).toEqual([]);
  });
});

describe("keyDay", () => {
  it("reads the day in the names the API gives, and no other", () => {
    expect(keyDay("Passkey, 2026-12-11")?.toISOString()).toBe("2026-12-11T00:00:00.000Z");
    expect(keyDay("Security key, 2026-01-02")).toBeDefined();
    expect(keyDay("My key")).toBeUndefined();
    expect(keyDay("Passkey, 2026-99-99")).toBeUndefined();
  });
});

describe("changing the address", () => {
  const wantEmail = (email = "sam.new@example.test", locale = "fr") => form({ intent: "want", action: "email", email, locale });

  it("confirms first, then sends the code in the page's language", async () => {
    const h = harness();
    const view = await runMethodsStep(h.deps, { step: "idle" }, wantEmail(" sam.new@example.test "));
    expect(view.step).toBe("email_code");
    expect(h.calls.map((c) => c[0])).toEqual(["confirm", "startEmail"]);
    expect(h.calls[1]![1]).toEqual({ state: "ok-1", email: "sam.new@example.test", language: "fr" });
    expect(h.cookies.email).toBe("email-1");
  });

  it("uses a confirmation already made", async () => {
    const h = harness({}, { confirmed: "ok-0" });
    await runMethodsStep(h.deps, { step: "idle" }, wantEmail("sam.new@example.test", "en"));
    expect(h.calls).toEqual([["startEmail", { state: "ok-0", email: "sam.new@example.test", language: "en" }]]);
  });

  it("refuses an empty or long address before asking anyone", async () => {
    const h = harness();
    expect((await runMethodsStep(h.deps, { step: "idle" }, wantEmail(" "))).error).toBe("invalid");
    expect((await runMethodsStep(h.deps, { step: "idle" }, wantEmail("a".repeat(201)))).error).toBe("invalid");
    expect(h.calls).toEqual([]);
  });

  it("says when the address cannot be used", async () => {
    const h = harness({ startEmail: async () => refused("validation_failed", 422) }, { confirmed: "ok-0" });
    expect(await runMethodsStep(h.deps, { step: "idle" }, wantEmail())).toEqual({ step: "idle", error: "invalid" });
  });

  it("finishes with the code, and forgets the state", async () => {
    const h = harness({}, { email: "email-1" });
    const view = await runMethodsStep(h.deps, { step: "email_code" }, form({ intent: "email_code", code: "123 456" }));
    expect(view).toEqual({ step: "idle", done: "email_changed" });
    expect(h.calls).toEqual([["finishEmail", { state: "email-1", code: "123456" }]]);
    expect(h.cookies.email).toBeUndefined();
  });

  it("keeps asking after a wrong code, and stops when it ran out", async () => {
    const wrong = harness({ finishEmail: async () => refused("wrong_code") }, { email: "email-1" });
    const prev: MethodsView = { step: "email_code" };
    expect(await runMethodsStep(wrong.deps, prev, form({ intent: "email_code", code: "000000" }))).toEqual({ step: "email_code", error: "wrong_code" });
    expect(wrong.cookies.email).toBe("email-1");
    expect((await runMethodsStep(wrong.deps, prev, form({ intent: "email_code", code: "12" }))).error).toBe("wrong_code");

    const expired = harness({ finishEmail: async () => refused("sign_in_expired") }, { email: "email-1" });
    expect(await runMethodsStep(expired.deps, prev, form({ intent: "email_code", code: "123456" }))).toEqual({ step: "idle", error: "expired" });
    expect(expired.cookies.email).toBeUndefined();
    expect(await runMethodsStep(harness().deps, prev, form({ intent: "email_code", code: "123456" }))).toEqual({ step: "idle", error: "expired" });
  });

  const workspace = "01a26996-86f9-7e50-a72d-4fbbad2d4456";

  it("suspends a workspace once the admin confirmed who they are", async () => {
    const h = harness({ confirm: async () => ({ ok: true, data: { next: "password", state: "c-1" } }) });
    const view = await runMethodsStep(h.deps, idle, form({ intent: "want", action: "suspend", workspace, reason: " Ticket 0042 " }));
    expect(view).toEqual({ step: "password", wanted: { action: "suspend", workspace, reason: "Ticket 0042" } });

    const next = harness({}, h.cookies);
    expect(await runMethodsStep(next.deps, view, form({ intent: "password", password: "Fictional-1!" }))).toEqual({ step: "idle", done: "suspended" });
    expect(next.calls.at(-1)).toEqual(["suspend", { w: workspace, on: true, reason: "Ticket 0042", confirmation: "ok-1" }]);
  });

  it("lifts a suspension without asking again while confirmed", async () => {
    const h = harness({}, { confirmed: "ok-0" });
    expect(await runMethodsStep(h.deps, idle, form({ intent: "want", action: "unsuspend", workspace, reason: "Ticket 0043" }))).toEqual({ step: "idle", done: "unsuspended" });
    expect(h.calls).toEqual([["suspend", { w: workspace, on: false, reason: "Ticket 0043", confirmation: "ok-0" }]]);
  });

  it("refuses a suspension without a reason or a workspace before asking anyone", async () => {
    for (const fields of [
      { action: "suspend", workspace, reason: " " },
      { action: "suspend", workspace, reason: "x".repeat(501) },
      { action: "suspend", workspace: "../tenants", reason: "Ticket 0044" },
    ]) {
      const h = harness();
      expect(await runMethodsStep(h.deps, idle, form({ intent: "want", ...fields }))).toEqual({ step: "idle", error: "invalid" });
      expect(h.calls).toEqual([]);
    }
  });

  const account = "01a266ec-f789-788f-8c6f-e5c19a7d7c70";

  it("locks, unlocks and closes an account once the admin confirmed who they are", async () => {
    for (const [action, done] of [
      ["lock", "locked"],
      ["unlock", "unlocked"],
      ["close", "closed"],
    ] as const) {
      const h = harness({}, { confirmed: "ok-0" });
      expect(await runMethodsStep(h.deps, idle, form({ intent: "want", action, account, reason: " Ticket 0050 " }))).toEqual({ step: "idle", done });
      expect(h.calls).toEqual([[action, { a: account, reason: "Ticket 0050", confirmation: "ok-0" }]]);
    }
  });

  it("says why closing was refused", async () => {
    for (const code of ["last_owner", "account_closed", "conflict"] as const) {
      const h = harness({ account: async () => refused(code, 409) }, { confirmed: "ok-0" });
      expect(await runMethodsStep(h.deps, idle, form({ intent: "want", action: "close", account, reason: "Ticket 0051" }))).toEqual({ step: "idle", error: code });
    }
  });

  it("refuses a change to an account without a fitting reason before asking anyone", async () => {
    for (const fields of [
      { action: "lock", account, reason: " " },
      { action: "lock", account, reason: "x".repeat(201) },
      { action: "close", account, reason: "x".repeat(501) },
      { action: "close", account: "../me", reason: "Ticket 0052" },
    ]) {
      const h = harness();
      expect(await runMethodsStep(h.deps, idle, form({ intent: "want", ...fields }))).toEqual({ step: "idle", error: "invalid" });
      expect(h.calls).toEqual([]);
    }
  });
});
