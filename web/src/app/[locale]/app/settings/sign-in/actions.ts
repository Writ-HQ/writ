"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { routing } from "@/i18n/routing";
import type { SignOutEverywhereResult } from "@/components/settings/sign-out-everywhere";
import { callApi } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import { runOwnMethodsStep } from "@/lib/auth/methods-action";
import { redirectForProblem, requireSession } from "@/lib/auth/server";
import { signOutEverywhereOutcome } from "@/lib/auth/sign-out-everywhere";
import type { MethodsView } from "@/lib/auth/methods-flow";

/**
 * One step of changing one's own sign-in methods (decision 0069, phase
 * 2b). Never logs what was typed.
 */
export async function changeSignInMethods(prev: MethodsView, form: FormData): Promise<MethodsView> {
  const asked = form.get("locale");
  const locale = typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale;
  const view = await runOwnMethodsStep(locale, `/${locale}/app/settings/sign-in`, prev, form);
  if (view.done) refresh();
  return view;
}

/**
 * Ends every login of the person's, this one included (decision 0069).
 * The browser then signs out at Zitadel.
 */
export async function signOutEverywhere(asked: string): Promise<SignOutEverywhereResult> {
  const locale = hasLocale(routing.locales, asked) ? asked : routing.defaultLocale;
  const here = `/${locale}/app/settings/sign-in`;
  const session = await requireSession(locale, here);
  const api = apiFor(session);
  if (!api) return { ok: false, error: "not_set_up" };
  const outcome = signOutEverywhereOutcome(await callApi<unknown>(() => api.POST("/v1/me/sign-out-everywhere")));
  if (outcome.kind === "sign_in") redirectForProblem(outcome.problem, session, locale, here);
  if (outcome.kind === "done") return { ok: true };
  return { ok: false, error: outcome.kind === "not_set_up" ? "not_set_up" : "failed" };
}
