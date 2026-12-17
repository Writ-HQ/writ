"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";
import { z } from "zod";

import { routing } from "@/i18n/routing";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { ACCOUNT_STATUSES } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import type { components } from "@/lib/api/schema.gen";
import { runOwnMethodsStep } from "@/lib/auth/methods-action";
import type { MethodsView } from "@/lib/auth/methods-flow";
import { workspaceContext } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export type AccountPage = components["schemas"]["AdminAccountPage"];

const search = z.object({
  query: z.string().trim().min(1).max(100),
  status: z.enum(ACCOUNT_STATUSES).optional(),
  platform_admin: z.boolean().optional(),
  no_workspace: z.boolean().optional(),
  cursor: z.string().max(500).optional(),
});

/**
 * Searches accounts by name or address (decision 0078). The text names
 * people, so it goes to the API in a body, never a URL. Platform admins
 * belong to no workspace for this; the API refuses anyone else.
 */
export async function searchAccounts(locale: string, input: unknown): Promise<ActionResult<AccountPage>> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const parsed = search.safeParse(input);
  if (!parsed.success) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/accounts/search", { body: { ...parsed.data, limit: LIST_PAGE } }));
  return settle(got, session, locale, (page) => page);
}

/**
 * One step of locking, unlocking or closing an account (decision 0078):
 * the platform admin confirms who they are first, as for suspending a
 * workspace. Never logs what was typed.
 */
export async function changeAccount(prev: MethodsView, form: FormData): Promise<MethodsView> {
  const asked = form.get("locale");
  const locale = typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale;
  const account = form.get("account") ?? (prev.wanted && "account" in prev.wanted ? prev.wanted.account : "");
  const here = typeof account === "string" && UUID.test(account) ? `/${locale}/app/admin/accounts/${account}` : `/${locale}/app/admin/accounts`;
  const view = await runOwnMethodsStep(locale, here, prev, form);
  if (view.done) refresh();
  return view;
}
