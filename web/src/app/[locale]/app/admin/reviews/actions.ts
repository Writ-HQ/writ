"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { routing } from "@/i18n/routing";
import { parseDecision } from "@/lib/reviews/reviews";
import { workspaceContext } from "@/lib/workspace/server";

// A platform admin's decision on a trial's large first mailing (decision
// 0067). Platform admins belong to no workspace for this, so the session is
// enough; the API refuses anyone else.

export async function approveReview(locale: string, tenantId: string, mailingId: string): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const body = parseDecision(tenantId, mailingId);
  if (!body) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/mailing-reviews/approve", { body }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function refuseReview(locale: string, tenantId: string, mailingId: string, note: string): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const body = parseDecision(tenantId, mailingId, note);
  if (!body) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/mailing-reviews/refuse", { body }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}
