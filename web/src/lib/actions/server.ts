import "server-only";

import type { Locale } from "../../i18n/routing";
import type { ApiResult } from "../api/call";
import { redirectForProblem } from "../auth/server";
import type { Session } from "../auth/session";
import { done, fromFailure, type ActionResult } from "./result";

const SIGN_IN_AGAIN = new Set(["unauthenticated", "mfa_required", "session_ended", "account_disabled", "not_configured"]);

/**
 * Turns an API result into an action's result. A session the API no longer
 * accepts goes to sign in again, as a page load would.
 */
export function settle<T, U = T>(result: ApiResult<T>, session: Session, locale: Locale, map?: (data: T) => U): ActionResult<U> {
  if (result.ok) return done(map ? map(result.data) : (result.data as unknown as U));
  if (SIGN_IN_AGAIN.has(result.problem)) redirectForProblem(result.problem, session, locale, `/${locale}/app`);
  return fromFailure(result);
}
