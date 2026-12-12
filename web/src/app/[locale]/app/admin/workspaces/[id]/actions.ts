"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { routing } from "@/i18n/routing";
import { runOwnMethodsStep } from "@/lib/auth/methods-action";
import type { MethodsView } from "@/lib/auth/methods-flow";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * One step of suspending a workspace or lifting its suspension (decision
 * 0076): the platform admin confirms who they are first, as for changing
 * their own sign-in methods. The API checks they are a platform admin.
 * Never logs what was typed.
 */
export async function changeSuspension(prev: MethodsView, form: FormData): Promise<MethodsView> {
  const asked = form.get("locale");
  const locale = typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale;
  const workspace = form.get("workspace") ?? (prev.wanted && "workspace" in prev.wanted ? prev.wanted.workspace : "");
  const here = typeof workspace === "string" && UUID.test(workspace) ? `/${locale}/app/admin/workspaces/${workspace}` : `/${locale}/app/admin/workspaces`;
  const view = await runOwnMethodsStep(locale, here, prev, form);
  if (view.done) refresh();
  return view;
}
