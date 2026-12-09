"use client";

import { useTranslations } from "next-intl";
import { useCallback, useTransition } from "react";
import { toast } from "sonner";

import { errorText } from "./errors";
import type { ActionError, ActionResult } from "./result";

/**
 * Runs a server action with a pending state. A failure shows as a toast in
 * the reader's language (with the request id, for support), and a success
 * toasts `success` when given. Resolves to the action's result, so a form
 * can also put field problems beside their fields. `words` replaces the
 * general wording of an error code where the page knows better what it
 * means (a 409 on a name is a name in use, not someone else's change).
 */
export function useAction<A extends unknown[], T>(action: (...args: A) => Promise<ActionResult<T>>) {
  const t = useTranslations("App.errors");
  const [pending, startTransition] = useTransition();
  const run = useCallback(
    (args: A, success?: string, words?: Partial<Record<ActionError, string>>) =>
      new Promise<ActionResult<T>>((resolve) => {
        startTransition(async () => {
          let result: ActionResult<T>;
          try {
            result = await action(...args);
          } catch (e) {
            // A redirect (to sign in again) is thrown by Next.js: let it go.
            if (isNextControlFlow(e)) throw e;
            result = { ok: false, error: "unavailable" };
          }
          if (result.ok) {
            if (success) toast.success(success);
          } else {
            toast.error(words?.[result.error] ?? errorText(t, result.error), result.requestId ? { description: t("reference", { id: result.requestId }) } : undefined);
          }
          resolve(result);
        });
      }),
    [action, t],
  );
  return { run, pending };
}

function isNextControlFlow(e: unknown): boolean {
  const digest = (e as { digest?: unknown } | null)?.digest;
  return typeof digest === "string" && (digest.startsWith("NEXT_REDIRECT") || digest === "NEXT_NOT_FOUND" || digest.startsWith("NEXT_HTTP_ERROR_FALLBACK"));
}
