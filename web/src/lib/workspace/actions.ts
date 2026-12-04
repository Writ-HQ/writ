"use server";

import { hasLocale } from "next-intl";
import { redirect } from "next/navigation";

import { routing } from "../../i18n/routing";
import { settle } from "../actions/server";
import { badInput, type ActionResult } from "../actions/result";
import { callApi } from "../api/call";
import { parseNewWorkspace, type NewWorkspaceValues } from "./create";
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
