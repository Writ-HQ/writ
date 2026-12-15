import "server-only";

import { cookies } from "next/headers";

import { callApi, type ApiResult } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import type { Locale } from "@/i18n/routing";
import { readAuthConfig } from "@/lib/auth/config";
import { runMethodsStep, type MethodsView, type StateKind } from "@/lib/auth/methods-flow";
import { methodsCookie, ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { redirectForProblem, requireSession } from "@/lib/auth/server";

/**
 * One step of a change the person confirms first, on the page at `here`
 * (Settings -> Your sign-in, the profile page, or a workspace in the
 * admin panel): runMethodsStep with its
 * cookies and the API, as the person. Never logs what was typed.
 */
export async function runOwnMethodsStep(locale: Locale, here: string, prev: MethodsView, form: FormData): Promise<MethodsView> {
  const session = await requireSession(locale, here);
  const api = apiFor(session);
  const config = readAuthConfig();
  if (!api || !config.ok || !ownSignInConfigured()) return { step: "idle", error: "not_set_up" };
  const jar = await cookies();
  const cookie = (kind: StateKind) => methodsCookie(config.config.secure, kind);
  // A session that has ended goes to sign in; anything else is the page's.
  const checked = <T>(result: ApiResult<T>): ApiResult<T> => {
    if (!result.ok && (result.problem === "unauthenticated" || result.problem === "mfa_required" || result.problem === "session_ended" || result.problem === "account_disabled")) {
      redirectForProblem(result.problem, session, locale, here);
    }
    return result;
  };
  return runMethodsStep(
    {
      confirm: async (body) => checked(await callApi(() => api.POST("/v1/me/sign-in-methods/confirm", { body }))),
      add: async (body) => checked(await callApi(() => api.POST("/v1/me/sign-in-methods/add", { body }))),
      finish: async (body) => checked(await callApi<unknown>(() => api.POST("/v1/me/sign-in-methods/add/finish", { body }))),
      remove: async (body) => checked(await callApi<unknown>(() => api.POST("/v1/me/sign-in-methods/remove", { body }))),
      startEmail: async (body) => checked(await callApi(() => api.POST("/v1/me/email", { body }))),
      finishEmail: async (body) => checked(await callApi<unknown>(() => api.POST("/v1/me/email/finish", { body }))),
      suspend: async (workspace, suspended, body) =>
        checked(
          await callApi<unknown>(() =>
            api.POST(suspended ? "/v1/admin/workspaces/{workspace_id}/suspend" : "/v1/admin/workspaces/{workspace_id}/unsuspend", {
              params: { path: { workspace_id: workspace } },
              body,
            }),
          ),
        ),
      account: async (account, action, body) =>
        checked(
          await callApi<unknown>(() => {
            const options = { params: { path: { account_id: account } }, body };
            if (action === "lock") return api.POST("/v1/admin/accounts/{account_id}/lock", options);
            if (action === "unlock") return api.POST("/v1/admin/accounts/{account_id}/unlock", options);
            return api.POST("/v1/admin/accounts/{account_id}/close", options);
          }),
        ),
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
}
