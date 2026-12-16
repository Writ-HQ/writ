import { describe, expect, it } from "vitest";

import { signOutEverywhereOutcome } from "./sign-out-everywhere";

describe("signing out everywhere", () => {
  it("signs this browser out once the API has ended every login", () => {
    expect(signOutEverywhereOutcome({ ok: true, data: undefined })).toEqual({ kind: "done" });
  });

  it("sends a login that was already over to sign in", () => {
    for (const problem of ["unauthenticated", "mfa_required", "session_ended", "account_disabled"] as const) {
      expect(signOutEverywhereOutcome({ ok: false, problem, status: 401 })).toEqual({ kind: "sign_in", problem });
    }
  });

  it("says when the server cannot end logins, and anything else may be tried again", () => {
    expect(signOutEverywhereOutcome({ ok: false, problem: "unavailable", status: 503, code: "provider_not_configured" })).toEqual({ kind: "not_set_up" });
    expect(signOutEverywhereOutcome({ ok: false, problem: "unavailable", status: 503 })).toEqual({ kind: "failed" });
    expect(signOutEverywhereOutcome({ ok: false, problem: "failed", status: 500 })).toEqual({ kind: "failed" });
  });
});
