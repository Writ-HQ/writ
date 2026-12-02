import { type ApiClient, type ApiError, createApiClient } from "./api/client";

// The pages a visitor reaches from a tenant's link (a signup form, a
// confirmation link, an unsubscribe link) call the API from the browser,
// so that each visitor is counted by their own address (decision 0023).
// The API allows only this site's origin (its WEB_URL). The address is
// fixed when the app is built; without it those pages say they cannot
// load.
const publicApiUrl = process.env.NEXT_PUBLIC_API_URL ?? "";

export function publicApi(): ApiClient | null {
  return publicApiUrl ? createApiClient(publicApiUrl) : null;
}

/** The fields of a signup form that the API can find a problem with. */
export const SIGNUP_FIELDS = ["first_name", "last_name", "email", "phone", "consent"] as const;
export type SignupField = (typeof SIGNUP_FIELDS)[number];
export type Problem = "required" | "invalid";

/**
 * Reads a 422 response's details into a problem for each field. Details for
 * anything else are left out; the page shows a general error for those.
 */
export function fieldProblems(error: ApiError | undefined): Partial<Record<SignupField, Problem>> {
  const out: Partial<Record<SignupField, Problem>> = {};
  for (const detail of error?.details ?? []) {
    const field = SIGNUP_FIELDS.find((f) => f === detail.field);
    if (field && !out[field]) {
      out[field] = detail.code === "required" ? "required" : "invalid";
    }
  }
  return out;
}

/** Splits plain text into paragraphs at blank lines. */
export function paragraphs(text: string | undefined): string[] {
  return (text ?? "")
    .replace(/\r\n?/g, "\n")
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean);
}

/** Splits a postal address into its lines. */
export function addressLines(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
}
