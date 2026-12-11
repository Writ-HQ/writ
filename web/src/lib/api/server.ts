import "server-only";

import createClient from "openapi-fetch";
import { cache } from "react";

import type { Session } from "../auth/session";
import { callApi, type ApiResult } from "./call";
import type { ApiClient } from "./client";
import type { components, paths } from "./schema.gen";

// Calls to the Go API as the signed-in user, from server code only
// (server components, server actions, route handlers). The access token
// goes in the Authorization header and nowhere else: never to the
// browser, never into a log.

export type CurrentUser = components["schemas"]["CurrentUser"];

/** How long one request may take before it counts as unavailable. */
const TIMEOUT_MS = 10_000;

/** The API's base URL, or undefined when API_URL is not set. */
export function apiUrl(): string | undefined {
  return process.env.API_URL?.trim() || undefined;
}

/** A client that sends the session's access token, or undefined without API_URL. */
export function apiFor(session: Session): ApiClient | undefined {
  const baseUrl = apiUrl();
  if (!baseUrl) return undefined;
  return createClient<paths>({
    baseUrl,
    headers: { Authorization: `Bearer ${session.accessToken}` },
    // Per user: never cached or shared between requests.
    cache: "no-store",
    fetch: (request) => fetch(new Request(request, { signal: AbortSignal.timeout(TIMEOUT_MS) })),
  });
}

/** GET /v1/me: the signed-in user's account, read once per request by the layout and the page alike. */
export const getMe = cache(async (session: Session): Promise<ApiResult<CurrentUser>> => {
  const api = apiFor(session);
  if (!api) {
    console.error("api: API_URL is not set");
    return { ok: false, problem: "not_configured" };
  }
  return callApi(() => api.GET("/v1/me"));
});
