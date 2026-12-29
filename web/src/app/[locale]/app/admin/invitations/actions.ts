"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";

import { routing } from "@/i18n/routing";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { isUuid, parseWritInvitation } from "@/lib/admin/invitations";
import { callApi } from "@/lib/api/call";
import { workspaceContext } from "@/lib/workspace/server";

// Inviting someone to Writ itself (decision 0105). Platform admins belong
// to no workspace for this; the API refuses anyone else.

export async function inviteToWrit(locale: string, input: unknown): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale)) return badInput;
  const body = parseWritInvitation(input);
  if (!body) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/invitations", { body }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function revokeInvitationToWrit(locale: string, id: string): Promise<ActionResult> {
  if (!hasLocale(routing.locales, locale) || !isUuid(id)) return badInput;
  const { session, api } = await workspaceContext(locale);
  const got = await callApi(() => api.POST("/v1/admin/invitations/{admin_invitation_id}/revoke", { params: { path: { admin_invitation_id: id } } }));
  const result = settle(got, session, locale, () => null);
  if (result.ok) refresh();
  return result;
}
