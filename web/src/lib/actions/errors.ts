import type { useTranslations } from "next-intl";

import type { ActionResult } from "./result";

type ActionError = Extract<ActionResult, { ok: false }>["error"];

// Words an action's error for the reader. Messages live under App.errors,
// keyed by code; a code the page has no words for (the API may add some)
// falls back to the general one rather than showing a raw code.

export type ErrorTranslator = ReturnType<typeof useTranslations<"App.errors">>;

export function errorText(t: ErrorTranslator, error: ActionError): string {
  // Any code may come back, so look it up as a plain string: one with no
  // message falls back.
  const words = t as unknown as { (key: string): string; has(key: string): boolean };
  return words.has(error) ? words(error) : words("failed");
}
