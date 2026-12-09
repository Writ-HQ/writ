"use server";

import { hasLocale } from "next-intl";
import { redirect } from "next/navigation";

import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { redirectForProblem, requireSession } from "@/lib/auth/server";
import { rememberWorkspace } from "@/lib/workspace/server";
import type { TenantKind } from "@/lib/workspace/workspace";
import { isToken } from "@/lib/workspace/team";

// Seeing and accepting an invitation (decision 0010). The token goes to the
// API in the body, never in a URL. The API accepts only for the address
// invited, verified by the identity provider.

export type InvitationSummary = { workspace: string; kind: TenantKind; role: "owner" | "admin" | "staff" | "volunteer"; expiresAt: string };

async function signedIn(locale: string) {
  if (!hasLocale(routing.locales, locale)) return null;
  const session = await requireSession(locale, `/${locale}/invite`);
  const api = apiFor(session);
  if (!api) redirectForProblem("not_configured", session, locale);
  return { locale, session, api };
}

export async function previewInvitation(locale: string, token: string): Promise<ActionResult<InvitationSummary>> {
  const ctx = await signedIn(locale);
  if (!ctx || !isToken(token)) return badInput;
  const got = await callApi(() => ctx.api.POST("/v1/invitations/preview", { body: { token } }));
  return settle(got, ctx.session, ctx.locale, (p) => ({ workspace: p.tenant_name, kind: p.tenant_kind, role: p.role, expiresAt: p.expires_at }));
}

/** Accepts, makes the new workspace the current one, and opens it. */
export async function acceptInvitation(locale: string, token: string): Promise<ActionResult> {
  const ctx = await signedIn(locale);
  if (!ctx || !isToken(token)) return badInput;
  const got = await callApi(() => ctx.api.POST("/v1/invitations/accept", { body: { token } }));
  const result = settle(got, ctx.session, ctx.locale, (tenant) => tenant.id);
  if (!result.ok) return result;
  await rememberWorkspace(result.data);
  redirect(`/${ctx.locale}/app`);
}
