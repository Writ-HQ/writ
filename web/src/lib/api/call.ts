import type { SignInProblem } from "../auth/paths";
import type { ApiError } from "./client";

// What the web app does with the API's answers, in one place. The API's
// rules (openapi/openapi.yaml, decision 0004):
//   401 unauthenticated   the token is missing or invalid: sign in again
//   401 mfa_required      sign in again, with a second factor
//   401 session_ended     a password reset ended this login: sign in again
//   401 account_disabled  signing in again does not help: say so
//   503 service_unavailable  not processed; retry, never sign the user out
//   503 provider_not_configured  this server is not set up for email or
//                        Meta: retrying does not help; the page says so

export type ApiProblem =
  | "unauthenticated"
  | "mfa_required"
  | "session_ended"
  | "account_disabled"
  /** The API, or the identity provider behind it, cannot be reached. */
  | "unavailable"
  /** API_URL is not set. */
  | "not_configured"
  /** Any other error: a bug, or a request the API refused. */
  | "failed";

export type ApiResult<T> = { ok: true; data: T } | ApiFailure;

/**
 * A request that did not succeed. `code` and `details` are the API's error
 * body, when there was one: what a form needs to say which field is wrong.
 */
export type ApiFailure = {
  ok: false;
  problem: ApiProblem;
  status?: number;
  requestId?: string;
  code?: ApiError["code"];
  details?: NonNullable<ApiError["details"]>;
};

/** One request, as openapi-fetch returns it. */
export type Attempt<T> = () => Promise<{ data?: T; error?: unknown; response: Response }>;

/** Waits before each retry of a 503 or a refused connection. */
export const RETRY_DELAYS_MS = [250, 1000];

type Options = { delays?: number[]; sleep?: (ms: number) => Promise<void> };

/**
 * Runs a request, retrying when the API says it did not process it (503)
 * or the connection was refused. A request that timed out is not retried:
 * it may have been processed.
 */
export async function callApi<T>(attempt: Attempt<T>, { delays = RETRY_DELAYS_MS, sleep = wait }: Options = {}): Promise<ApiResult<T>> {
  for (let i = 0; ; i++) {
    const canRetry = i < delays.length;
    let outcome: Awaited<ReturnType<Attempt<T>>>;
    try {
      outcome = await attempt();
    } catch (error) {
      if (isRefused(error) && canRetry) {
        await sleep(delays[i]!);
        continue;
      }
      console.error("api: request failed", { kind: error instanceof Error ? error.name : typeof error });
      return { ok: false, problem: "unavailable" };
    }

    const { data, error, response } = outcome;
    if (response.ok) return { ok: true, data: data as T };
    if (response.status === 503 && canRetry && !notSetUp(error)) {
      await sleep(delays[i]!);
      continue;
    }

    const body = isApiError(error) ? error : undefined;
    const problem = problemFor(response.status, body?.code);
    // The request ID ties this to the API's own log. No body, no token.
    console.warn("api: error response", { status: response.status, code: body?.code, requestId: body?.request_id });
    return {
      ok: false,
      problem,
      status: response.status,
      ...(body ? { requestId: body.request_id, code: body.code } : {}),
      ...(body?.details ? { details: body.details } : {}),
    };
  }
}

export function problemFor(status: number, code: string | undefined): ApiProblem {
  if (status === 401) {
    if (code === "account_disabled" || code === "mfa_required" || code === "session_ended") return code;
    return "unauthenticated";
  }
  if (status === 503 && code === "provider_not_configured") return "failed";
  if (status === 502 || status === 503 || status === 504) return "unavailable";
  return "failed";
}

/** A 503 saying this server is not set up for a provider, which no retry changes. */
function notSetUp(error: unknown): boolean {
  return isApiError(error) && error.code === "provider_not_configured";
}

/** A token the API refuses within this long of signing in is not sent back to sign in, which would loop. */
export const FRESH_SIGN_IN_SECONDS = 120;

export type NextStep = { kind: "sign-in"; prompt?: "login" } | { kind: "page"; problem: SignInProblem };

/** What to show or where to go after a problem. */
export function nextStep(problem: ApiProblem, signedInAt: number, now: number): NextStep {
  const justSignedIn = now - signedInAt < FRESH_SIGN_IN_SECONDS;
  switch (problem) {
    case "unauthenticated":
      return justSignedIn ? { kind: "page", problem: "rejected" } : { kind: "sign-in" };
    case "mfa_required":
    case "session_ended":
      return justSignedIn ? { kind: "page", problem: "rejected" } : { kind: "sign-in", prompt: "login" };
    case "account_disabled":
      return { kind: "page", problem: "disabled" };
    case "not_configured":
      return { kind: "page", problem: "not-set-up" };
    case "unavailable":
    case "failed":
      return { kind: "page", problem: "unavailable" };
  }
}

function isApiError(value: unknown): value is ApiError {
  return typeof value === "object" && value !== null && typeof (value as ApiError).code === "string";
}

// fetch rejects with a TypeError when it cannot connect at all.
function isRefused(error: unknown): boolean {
  return error instanceof TypeError;
}

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
