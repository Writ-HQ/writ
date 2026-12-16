import type { ApiProblem, ApiResult } from "../api/call";

/** What the page does once the API has answered "sign out everywhere" (decision 0069). */
export type SignOutEverywhereOutcome = { kind: "done" } | { kind: "sign_in"; problem: ApiProblem } | { kind: "not_set_up" } | { kind: "failed" };

const SIGN_IN_AGAIN: readonly ApiProblem[] = ["unauthenticated", "mfa_required", "session_ended", "account_disabled"];

/**
 * done: every login has ended, so this browser signs out at Zitadel too.
 * sign_in: this login was already over; it goes where any such request
 * goes. not_set_up: the server cannot end logins (it does not ask Zitadel
 * about tokens). Anything else may work on a second try.
 */
export function signOutEverywhereOutcome(result: ApiResult<unknown>): SignOutEverywhereOutcome {
  if (result.ok) return { kind: "done" };
  if (SIGN_IN_AGAIN.includes(result.problem)) return { kind: "sign_in", problem: result.problem };
  if (result.code === "provider_not_configured") return { kind: "not_set_up" };
  return { kind: "failed" };
}
