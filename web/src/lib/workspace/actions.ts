"use server";

import { hasLocale } from "next-intl";
import { redirect } from "next/navigation";

import { routing } from "../../i18n/routing";
import { badInput, type ActionResult } from "../actions/result";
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
