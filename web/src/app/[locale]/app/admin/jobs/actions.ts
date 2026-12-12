"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { routing } from "@/i18n/routing";
import { workspaceContext } from "@/lib/workspace/server";

// A platform admin runs a background job again or cancels one (decision
// 0078). No confirmation: each is one click, and the API records it in
// the admin panel's activity.

const validId = (id: number) => Number.isSafeInteger(id) && id > 0;

export async function retryJob(locale: string, id: number): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale) || !validId(id)) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/jobs/{job_id}/retry", { params: { path: { job_id: id } } }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function cancelJob(locale: string, id: number): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale) || !validId(id)) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/jobs/{job_id}/cancel", { params: { path: { job_id: id } } }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}
