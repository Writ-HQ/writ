"use client";

import { useTranslations } from "next-intl";
import { useCallback, useTransition } from "react";
import { toast } from "sonner";

import { errorText } from "@/lib/actions/errors";
import type { ActionResult } from "@/lib/actions/result";
import { mailProblem, type MailStep } from "@/lib/email/email";

/**
 * useAction (lib/actions/use-action) for the Email screen: the same
 * pending state and toasts, but a failure the screen words itself (no one
 * to send to, email not set up, and so on) gets those words instead of
 * the app's general ones.
 */
export function useMailAction<A extends unknown[], T>(action: (...args: A) => Promise<ActionResult<T>>, step: MailStep) {
  const te = useTranslations("App.errors");
  const tm = useTranslations("App.email.errors");
  const [pending, startTransition] = useTransition();
  const run = useCallback(
    (args: A, success?: string) =>
      new Promise<ActionResult<T>>((resolve) => {
        startTransition(async () => {
          let result: ActionResult<T>;
          try {
            result = await action(...args);
          } catch (e) {
            if (isNextControlFlow(e)) throw e;
            result = { ok: false, error: "unavailable" };
          }
          if (result.ok) {
            if (success) toast.success(success);
          } else {
            const own = mailProblem(step, result.error, result.fields);
            toast.error(own ? tm(own) : errorText(te, result.error), result.requestId ? { description: te("reference", { id: result.requestId }) } : undefined);
          }
          resolve(result);
        });
      }),
    [action, step, te, tm],
  );
  return { run, pending };
}

function isNextControlFlow(e: unknown): boolean {
  const digest = (e as { digest?: unknown } | null)?.digest;
  return typeof digest === "string" && (digest.startsWith("NEXT_REDIRECT") || digest === "NEXT_NOT_FOUND" || digest.startsWith("NEXT_HTTP_ERROR_FALLBACK"));
}
