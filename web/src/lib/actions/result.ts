import type { ApiFailure } from "../api/call";
import type { components } from "../api/schema.gen";

// What a server action tells the page that called it. Errors are codes, for
// the page to word in the reader's language: the API's error code when it
// gave one, never its English message.

export type ApiErrorCode = components["schemas"]["ErrorCode"];
export type FieldProblem = components["schemas"]["ErrorDetailCode"];

export type ActionError =
  | ApiErrorCode
  /** The API could not be reached; nothing was changed. Try again. */
  | "unavailable"
  /** The request was refused for a reason the page does not word itself. */
  | "failed"
  /** The page sent something the action does not accept. */
  | "bad_input";

export type ActionResult<T = null> =
  | { ok: true; data: T }
  | { ok: false; error: ActionError; fields?: Record<string, FieldProblem>; requestId?: string };

export function done<T>(data: T): ActionResult<T> {
  return { ok: true, data };
}

export const badInput = { ok: false, error: "bad_input" } as const satisfies ActionResult<never>;

/**
 * An API failure as an action's result. Problems that need the user to sign
 * in again are handled before this (see settle in ./server).
 */
export function fromFailure(failure: ApiFailure): ActionResult<never> {
  const error: ActionError = failure.problem === "unavailable" ? "unavailable" : (failure.code ?? "failed");
  const fields: Record<string, FieldProblem> = {};
  for (const d of failure.details ?? []) if (d.field) fields[d.field] = d.code;
  return {
    ok: false,
    error,
    ...(Object.keys(fields).length ? { fields } : {}),
    ...(failure.requestId ? { requestId: failure.requestId } : {}),
  };
}
