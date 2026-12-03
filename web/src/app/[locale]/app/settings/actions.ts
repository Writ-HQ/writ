"use server";

import { hasLocale } from "next-intl";
import { refresh } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { routing, type Locale } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { roles } from "@/lib/workspace/roles";
import { requireWorkspace, type InWorkspace } from "@/lib/workspace/server";
import { assignableRoles, invitableRoles } from "@/lib/workspace/team";

// The Team page's changes. Each checks its input and the user's role (so
// it never sends what would be refused), then lets the API decide: it
// checks every rule again under a lock (decision 0009).

const id = z.uuid();
const role = z.enum(roles as [string, ...string[]]).transform((r) => r as (typeof roles)[number]);

async function inWorkspace(locale: string): Promise<(InWorkspace & { locale: Locale }) | null> {
  if (!hasLocale(routing.locales, locale)) return null;
  return { ...(await requireWorkspace(locale)), locale };
}

export async function changeRole(locale: string, memberId: string, newRole: string): Promise<ActionResult> {
  const input = z.object({ memberId: id, role }).safeParse({ memberId, role: newRole });
  const ctx = await inWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  if (!assignableRoles(ctx.current.role).includes(input.data.role)) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/members/{member_id}", {
      params: { path: { tenant_id: ctx.current.id, member_id: input.data.memberId } },
      body: { role: input.data.role },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function removeMember(locale: string, memberId: string): Promise<ActionResult> {
  const input = id.safeParse(memberId);
  const ctx = await inWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/members/{member_id}", { params: { path: { tenant_id: ctx.current.id, member_id: input.data } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Leaves the current workspace (removing one's own membership) and opens the app's home. */
export async function leaveWorkspace(locale: string, memberId: string): Promise<ActionResult> {
  const result = await removeMember(locale, memberId);
  if (!result.ok) return result;
  redirect(`/${locale}/app`);
}

const invitation = z.object({ email: z.email().max(320), role });

/** Invites an address; returns the one-time token, for the page to show as a link. */
export async function invite(locale: string, values: { email: string; role: string }): Promise<ActionResult<{ token: string }>> {
  const input = invitation.safeParse({ email: values?.email?.trim(), role: values?.role });
  const ctx = await inWorkspace(locale);
  if (!ctx) return badInput;
  if (!input.success) return { ok: false, error: "validation_failed", fields: { email: "invalid" } };
  if (!invitableRoles(ctx.current.role).includes(input.data.role)) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/invitations", { params: { path: { tenant_id: ctx.current.id } }, body: input.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, (data) => ({ token: data.token }));
  if (result.ok) refresh();
  return result;
}

export async function revokeInvitation(locale: string, invitationId: string): Promise<ActionResult> {
  const input = id.safeParse(invitationId);
  const ctx = await inWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/invitations/{invitation_id}", {
      params: { path: { tenant_id: ctx.current.id, invitation_id: input.data } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
