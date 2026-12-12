"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { routing } from "@/i18n/routing";
import { runOwnMethodsStep } from "@/lib/auth/methods-action";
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
