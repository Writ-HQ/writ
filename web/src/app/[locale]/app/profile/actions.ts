"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";
import { z } from "zod";

import { isAvatarChoice } from "@/components/dashboard/avatars";
import { routing, type Locale } from "@/i18n/routing";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { apiFor, getMe } from "@/lib/api/server";
import { runOwnMethodsStep } from "@/lib/auth/methods-action";
import type { MethodsView } from "@/lib/auth/methods-flow";
import { requireSession } from "@/lib/auth/server";

// The signed-in person's own profile (decision 0071): their name, their
// address (confirmed first, then proved with an emailed code) and leaving
// a workspace. Never logs what was typed.

const localeOf = (asked: unknown): Locale => (typeof asked === "string" && hasLocale(routing.locales, asked) ? asked : routing.defaultLocale);

const names = z.object({ given_name: z.string().trim().min(1).max(100), family_name: z.string().trim().min(1).max(100) });

export type MyProfile = { givenName: string; familyName: string; email: string };

/** Changes the person's name, at Zitadel and in Writ. */
export async function renameMe(locale: string, values: { givenName: string; familyName: string }): Promise<ActionResult<MyProfile>> {
  const loc = localeOf(locale);
  const input = names.safeParse({ given_name: values?.givenName, family_name: values?.familyName });
  if (!input.success) {
    const fields: Record<string, "invalid"> = {};
    for (const issue of input.error.issues) fields[issue.path[0] === "given_name" ? "givenName" : "familyName"] = "invalid";
    return { ok: false, error: "validation_failed", fields };
  }
  const session = await requireSession(loc, `/${loc}/app/profile`);
  const api = apiFor(session);
  if (!api) return { ok: false, error: "unavailable" };
  const result = settle(await callApi(() => api.PUT("/v1/me/profile", { body: input.data })), session, loc, (p) => ({
    givenName: p.given_name,
    familyName: p.family_name,
    email: p.email,
  }));
  if (result.ok) refresh();
  return result;
}

/** Saves the face the person chose (decision 0073), or null for their default. */
export async function chooseAvatar(locale: string, avatar: string | null): Promise<ActionResult> {
  const loc = localeOf(locale);
  if (avatar !== null && !isAvatarChoice(avatar)) return badInput;
  const session = await requireSession(loc, `/${loc}/app/profile`);
  const api = apiFor(session);
  if (!api) return { ok: false, error: "unavailable" };
  const result = settle(await callApi(() => api.PUT("/v1/me/avatar", { body: { avatar } })), session, loc, () => null);
  if (result.ok) refresh();
  return result;
}

/** One step of changing the person's address: confirm who they are, then the emailed code. */
export async function changeMyEmail(prev: MethodsView, form: FormData): Promise<MethodsView> {
  const locale = localeOf(form.get("locale"));
  const view = await runOwnMethodsStep(locale, `/${locale}/app/profile`, prev, form);
  if (view.done) refresh();
  return view;
}

/** Leaves a workspace: finds the person's own membership in its team, and removes it. */
export async function leaveWorkspaceFromProfile(locale: string, tenantId: string): Promise<ActionResult> {
  const loc = localeOf(locale);
  if (!z.uuid().safeParse(tenantId).success) return badInput;
  const session = await requireSession(loc, `/${loc}/app/profile`);
  const api = apiFor(session);
  if (!api) return { ok: false, error: "unavailable" };
  const me = await getMe(session);
  if (!me.ok) return settle(me, session, loc, () => null);
  let cursor: string | undefined;
  // A team of 2,000 at most: the list stops there.
  for (let page = 0; page < 20; page++) {
    const list = await callApi(() =>
      api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: tenantId }, query: { limit: 100, ...(cursor ? { cursor } : {}) } } }),
    );
    if (!list.ok) return settle(list, session, loc, () => null);
    const mine = list.data.data.find((m) => m.user_id === me.data.id);
    if (mine) {
      const result = settle(
        await callApi(() => api.DELETE("/v1/tenants/{tenant_id}/members/{member_id}", { params: { path: { tenant_id: tenantId, member_id: mine.id } } })),
        session,
        loc,
        () => null,
      );
      if (result.ok) refresh();
      return result;
    }
    if (!list.data.page.next_cursor) break;
    cursor = list.data.page.next_cursor;
  }
  return { ok: false, error: "not_found" };
}
