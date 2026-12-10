"use server";

import { hasLocale } from "next-intl";
import { redirect } from "next/navigation";

import { routing } from "../../i18n/routing";
import { settle } from "../actions/server";
import { badInput, type ActionResult } from "../actions/result";
import { callApi } from "../api/call";
import { parseNewWorkspace, workspaceKinds, type NewWorkspaceValues, type WorkspaceKind } from "./create";
import { parseSetup, setupGoals, setupLocales, type SetupGoal, type SetupLocale, type SetupPreview, type SetupValues } from "./setup";
import { rememberWorkspace, workspaceContext } from "./server";
import { isId } from "./workspace";

/**
 * Switches to another of the user's workspaces and opens its home. An id
 * the user does not belong to is refused, as if it did not exist.
 */
export async function switchWorkspace(locale: string, id: string): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale) || !isId(id)) return badInput;
  const { workspaces } = await workspaceContext(locale);
  if (!workspaces.some((w) => w.id === id)) return { ok: false, error: "not_found" };
  await rememberWorkspace(id);
  redirect(`/${locale}/app`);
}

/**
 * Creates a workspace with the user as its owner, on the clock they chose,
 * then makes it the current one and opens its home. Only platform admins
 * may unless the API allows self-service; the API decides (403
 * permission_denied otherwise).
 */
export async function createWorkspace(locale: string, values: NewWorkspaceValues): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const input = parseNewWorkspace(values);
  if (!input.ok) return { ok: false, error: "validation_failed", fields: input.fields };
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/tenants", { body: input.body }));
  const result = settle(got, session, locale, (tenant) => tenant.id);
  if (!result.ok) return result;
  await rememberWorkspace(result.data);
  redirect(`/${locale}/app`);
}

/**
 * What a new workspace's answers would make (decision 0066): the goals its
 * kind is offered, the sections they show and the starter items. Goals may
 * be empty, to learn which are offered.
 */
export async function previewSetup(
  locale: string,
  values: { kind: string; goals: string[]; languages: string[] },
): Promise<ActionResult<SetupPreview>> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const kind = values?.kind;
  const goals = Array.isArray(values?.goals) ? values.goals : null;
  const languages = Array.isArray(values?.languages) ? values.languages : null;
  if (!(workspaceKinds as readonly unknown[]).includes(kind) || !goals || !languages) return badInput;
  if (!goals.every((g) => (setupGoals as readonly unknown[]).includes(g)) || !languages.every((l) => (setupLocales as readonly unknown[]).includes(l))) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() =>
    api.POST("/v1/workspace-setup/preview", {
      body: { kind: kind as WorkspaceKind, goals: goals as SetupGoal[], languages: languages as SetupLocale[] },
    }),
  );
  return settle(got, session, locale);
}

/**
 * Creates a workspace from its answers, with the starter items left
 * switched on, then invites the people named, emailing each their link.
 * Opens Today; or the team in Settings when an invitation failed or could
 * not be emailed, so the owner sees who still needs one.
 */
export async function setUpWorkspace(locale: string, values: SetupValues): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const input = parseSetup(values);
  if (!input.ok) return { ok: false, error: "validation_failed", fields: input.fields };
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/tenants", { body: input.body }));
  const result = settle(got, session, locale, (tenant) => tenant.id);
  if (!result.ok) return result;
  const tenantId = result.data;
  await rememberWorkspace(tenantId);

  let allSent = true;
  for (const person of input.invites) {
    const sent = await callApi(() =>
      api.POST("/v1/tenants/{tenant_id}/invitations", {
        params: { path: { tenant_id: tenantId } },
        body: { email: person.email, role: person.role, send_email: true },
      }),
    );
    // A token back means this server sends no email: the link is for the
    // owner to send, from Settings.
    if (!sent.ok || sent.data.token) allSent = false;
  }
  redirect(allSent ? `/${locale}/app` : `/${locale}/app/settings#team`);
}
