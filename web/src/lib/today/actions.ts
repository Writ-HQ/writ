"use server";

import { refresh } from "next/cache";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

/**
 * Hides the getting-started checklist on the overview for everyone in the
 * workspace, or shows it again: owners and admins (tenant.update,
 * decision 0048).
 */
export async function setChecklistHidden(locale: string, hidden: boolean): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || typeof hidden !== "boolean") return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}", { params: { path: { tenant_id: ctx.current.id } }, body: { checklist_hidden: hidden } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
