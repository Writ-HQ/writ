"use server";

import { hasLocale } from "next-intl";

import { routing, type Locale } from "@/i18n/routing";
import type { ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import { requireSession } from "@/lib/auth/server";

const localeOf = (asked: unknown): Locale => (typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale);

/** Records that the person finished or skipped the welcome tour, so it is not shown again. */
export async function markTourSeen(locale: string): Promise<ActionResult> {
  const loc = localeOf(locale);
  const session = await requireSession(loc, `/${loc}/app`);
  const api = apiFor(session);
  if (!api) return { ok: false, error: "unavailable" };
  return settle(await callApi(() => api.POST("/v1/me/tour")), session, loc, () => null);
}
