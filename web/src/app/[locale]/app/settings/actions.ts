"use server";

import { refresh } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { can, roles } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";
import { assignableRoles, invitableRoles } from "@/lib/workspace/team";
import { isTimeZone } from "@/lib/workspace/time-zone";

// The Team page's changes. Each checks its input and the user's role (so
// it never sends what would be refused), then lets the API decide: it
// checks every rule again under a lock (decision 0009).

const id = z.uuid();
const role = z.enum(roles as [string, ...string[]]).transform((r) => r as (typeof roles)[number]);

export async function changeRole(locale: string, memberId: string, newRole: string): Promise<ActionResult> {
  const input = z.object({ memberId: id, role }).safeParse({ memberId, role: newRole });
  const ctx = await actionWorkspace(locale);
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
  const ctx = await actionWorkspace(locale);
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

const invitation = z.object({ email: z.email().max(320), role, send_email: z.boolean() });

/**
 * Invites an address. With sendEmail, Writ emails the link (token null);
 * otherwise, or on a server that sends no email, it returns the one-time
 * token, for the page to show as a link.
 */
export async function invite(
  locale: string,
  values: { email: string; role: string; sendEmail?: boolean },
): Promise<ActionResult<{ token: string | null }>> {
  const input = invitation.safeParse({ email: values?.email?.trim(), role: values?.role, send_email: values?.sendEmail ?? true });
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!input.success) return { ok: false, error: "validation_failed", fields: { email: "invalid" } };
  if (!invitableRoles(ctx.current.role).includes(input.data.role)) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/invitations", { params: { path: { tenant_id: ctx.current.id } }, body: input.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, (data) => ({ token: data.token ?? null }));
  if (result.ok) refresh();
  return result;
}

export async function revokeInvitation(locale: string, invitationId: string): Promise<ActionResult> {
  const input = id.safeParse(invitationId);
  const ctx = await actionWorkspace(locale);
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

/** Changes the workspace's clock: owners and admins (tenant.update). */
export async function setTimeZone(locale: string, zone: string): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !isTimeZone(zone)) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}", { params: { path: { tenant_id: ctx.current.id } }, body: { time_zone: zone } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
