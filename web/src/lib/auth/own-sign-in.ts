import "server-only";

import createClient from "openapi-fetch";

import { callApi, type ApiResult } from "../api/call";
import type { components, paths } from "../api/schema.gen";
import { apiUrl } from "../api/server";

// The web app's half of Writ's own sign-in pages (decision 0069): calls to
// the API's /v1/sign-in operations with the key only this server holds,
// and the cookie that carries the API's sealed state between steps.

export type SignInStep = components["schemas"]["SignInStep"];
export type SignInRequest = components["schemas"]["SignInRequest"];
export type SignInSetup = components["schemas"]["SignInSetup"];
export type SignInProviderStarted = components["schemas"]["SignInProviderStarted"];

type Operation =
  | "start"
  | "password"
  | "passkey"
  | "code"
  | "setup"
  | "setup/finish"
  | "request"
  | "sign-up"
  | "sign-up/code"
  | "sign-up/password"
  | "provider"
  | "provider/finish"
  | "provider/sign-up"
  | "provider/sign-up/code"
  | "forgot-password"
  | "reset-password/check"
  | "reset-password";

/** The secret the API checks (SIGNIN_CLIENT_KEY), or undefined. */
function clientKey(): string | undefined {
  return process.env.SIGNIN_CLIENT_KEY?.trim() || undefined;
}

/** Whether this site runs its own sign-in pages: the key and the API. */
export function ownSignInConfigured(): boolean {
  return !!clientKey() && !!apiUrl();
}

const TIMEOUT_MS = 10_000;

/**
 * One step: POST /v1/sign-in/<operation>. Every operation answers a
 * SignInStep but request, setup, provider, and those of a new account or a
 * forgotten password.
 */
export async function callSignIn<T = SignInStep>(
  operation: Operation,
  body: Record<string, unknown>,
  address: string | undefined,
): Promise<ApiResult<T>> {
  const baseUrl = apiUrl();
  const key = clientKey();
  if (!baseUrl || !key) {
    console.error("sign-in: API_URL or SIGNIN_CLIENT_KEY is not set");
    return { ok: false, problem: "not_configured" };
  }
  const headers: Record<string, string> = { "Writ-Sign-In-Key": key };
  if (address) headers["Writ-Client-Address"] = address;
  const api = createClient<paths>({
    baseUrl,
    headers,
    cache: "no-store",
    fetch: (request) => fetch(new Request(request, { signal: AbortSignal.timeout(TIMEOUT_MS) })),
  });
  // Typed per operation by openapi-fetch; the bodies are built by the
  // action from the form, checked by the API.
  const path = `/v1/sign-in/${operation}` as "/v1/sign-in/start";
  return callApi(() => api.POST(path, { body: body as never, params: { header: headers as never } })) as Promise<ApiResult<T>>;
}

/** The cookies for changing sign-in methods in Settings, kept as stepCookie's is. */
export function methodsCookie(secure: boolean, kind: "confirming" | "confirmed" | "email") {
  const name = `writ-sign-in-${kind}`;
  // A new address's code lasts half an hour, as a new account's does.
  return { name: secure ? `__Host-${name}` : name, options: stepCookie(secure, kind === "email" ? 30 * 60 : 600).options };
}

/** How long the API's state for a new account lasts: its emailed code's half hour. */
export const SIGN_UP_STEP_SECONDS = 30 * 60;

/** The cookie holding the API's sealed state, for ten minutes unless said. */
export function stepCookie(secure: boolean, maxAge = 600) {
  return {
    name: secure ? "__Host-writ-sign-in-step" : "writ-sign-in-step",
    options: { httpOnly: true, secure, sameSite: "lax" as const, path: "/", maxAge },
  };
}
