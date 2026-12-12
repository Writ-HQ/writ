"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { routing } from "@/i18n/routing";
import { workspaceContext } from "@/lib/workspace/server";

// A platform admin resolves, ignores or reopens an error (decision 0080).
// No confirmation: each is one click, undone by another, and the API
// records it in the admin panel's activity.

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const CHANGES = ["resolve", "ignore", "reopen"] as const;

export async function changeError(locale: string, id: string, change: (typeof CHANGES)[number]): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale) || !UUID.test(id) || !CHANGES.includes(change)) return badInput;
  const { session, api } = await workspaceContext(locale);
  const params = { params: { path: { error_id: id } } };
  const got = await callApi(() =>
    change === "resolve"
      ? api.POST("/v1/admin/errors/{error_id}/resolve", params)
      : change === "ignore"
        ? api.POST("/v1/admin/errors/{error_id}/ignore", params)
        : api.POST("/v1/admin/errors/{error_id}/reopen", params),
  );
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}
