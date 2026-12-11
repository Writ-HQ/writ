"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";
import { cookies } from "next/headers";

import { routing } from "@/i18n/routing";
import { callApi, type ApiResult } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import { readAuthConfig } from "@/lib/auth/config";
import { runMethodsStep, type MethodsView } from "@/lib/auth/methods-flow";
import { methodsCookie, ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { redirectForProblem, requireSession } from "@/lib/auth/server";

/**
 * One step of changing one's own sign-in methods (decision 0069, phase
 * 2b): runMethodsStep with its cookies and the API, as the person. Never
 * logs what was typed.
 */
export async function changeSignInMethods(prev: MethodsView, form: FormData): Promise<MethodsView> {
  const asked = form.get("locale");
  const locale = typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale;
  const here = `/${locale}/app/settings/sign-in`;
  const session = await requireSession(locale, here);
  const api = apiFor(session);
  const config = readAuthConfig();
  if (!api || !config.ok || !ownSignInConfigured()) return { step: "idle", error: "not_set_up" };
  const jar = await cookies();
  const cookie = (kind: "confirming" | "confirmed") => methodsCookie(config.config.secure, kind);
  // A session that has ended goes to sign in; anything else is the page's.
  const checked = <T>(result: ApiResult<T>): ApiResult<T> => {
    if (!result.ok && (result.problem === "unauthenticated" || result.problem === "mfa_required" || result.problem === "account_disabled")) {
      redirectForProblem(result.problem, session, locale, here);
    }
    return result;
  };
  const view = await runMethodsStep(
    {
      confirm: async (body) => checked(await callApi(() => api.POST("/v1/me/sign-in-methods/confirm", { body }))),
      add: async (body) => checked(await callApi(() => api.POST("/v1/me/sign-in-methods/add", { body }))),
      finish: async (body) => checked(await callApi<unknown>(() => api.POST("/v1/me/sign-in-methods/add/finish", { body }))),
      remove: async (body) => checked(await callApi<unknown>(() => api.POST("/v1/me/sign-in-methods/remove", { body }))),
      state: (kind) => jar.get(cookie(kind).name)?.value,
      saveState: (kind, state) => {
        const c = cookie(kind);
        jar.set(c.name, state, c.options);
      },
      clearState: (kind) => {
        const c = cookie(kind);
        jar.set(c.name, "", { ...c.options, maxAge: 0 });
      },
    },
    prev,
    form,
  );
  if (view.done) refresh();
  return view;
}
