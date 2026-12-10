"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { AMOUNT_MAX, AMOUNT_MIN, byHand, NAME_MAX, NOTE_MAX, PRICE_MAX, PRICE_MIN } from "@/lib/memberships/memberships";
import { hasMemberships } from "@/lib/memberships/server";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Memberships (decision 0062): types are owners' and admins'
// (membership.manage); owners, admins and staff record memberships and
// their terms (membership.write). The API checks both again.

async function workspaceFor(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !hasMemberships(ctx)) return { ctx: null, refused: badInput };
  if (!can(ctx.current.role, permission)) return { ctx: null, refused: { ok: false, error: "permission_denied" } as const };
  return { ctx, refused: null };
}

const name = z.string().min(1).max(NAME_MAX).nullable();
const typeBody = z
  .object({
    name_en: name,
    name_fr: name,
    term_months: z.union([z.literal(1), z.literal(3), z.literal(6), z.literal(12), z.literal(24), z.null()]),
    price_cents: z.number().int().min(PRICE_MIN).max(PRICE_MAX).nullable(),
  })
  .strict()
  .refine((b) => b.name_en !== null || b.name_fr !== null);

/** Adds a type. */
export async function createType(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const b = typeBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.manage");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/membership-types", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  const result = settle(got, ctx.session, ctx.locale, (t) => ({ id: t.id }));
  if (result.ok) refresh();
  return result;
}

const typeUpdate = z.object({ id: z.uuid(), archived: z.boolean(), body: typeBody }).strict();

/** Changes a type, or archives it (or brings it back). */
export async function updateType(locale: string, input: unknown): Promise<ActionResult> {
  const b = typeUpdate.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/membership-types/{type_id}", {
      params: { path: { tenant_id: ctx.current.id, type_id: b.data.id } },
      body: { ...b.data.body, archived: b.data.archived },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const amount = z.number().int().min(AMOUNT_MIN).max(AMOUNT_MAX).optional();
const note = z.string().max(NOTE_MAX).optional();

const createBody = z
  .object({
    person_id: z.uuid(),
    type_id: z.uuid(),
    starts_on: z.iso.date().optional(),
    paid_by: z.enum([...byHand, "later"]),
    amount_cents: amount,
    note,
  })
  .strict();

/** Makes someone a member; returns the membership's id. */
export async function createMembership(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const b = createBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.write");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/memberships", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (m) => ({ id: m.id }));
}

const renewBody = z.object({ paid_by: z.enum(byHand), amount_cents: amount, note }).strict();

/** Records a renewal by hand. */
export async function renewMembership(locale: string, id: string, input: unknown): Promise<ActionResult> {
  const b = renewBody.safeParse(input);
  if (!b.success || !z.uuid().safeParse(id).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/memberships/{membership_id}/renew", {
      params: { path: { tenant_id: ctx.current.id, membership_id: id } },
      body: b.data,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Cancels a membership; its terms stay. */
export async function cancelMembership(locale: string, id: string): Promise<ActionResult> {
  if (!z.uuid().safeParse(id).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/memberships/{membership_id}/cancel", { params: { path: { tenant_id: ctx.current.id, membership_id: id } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a membership recorded by mistake. */
export async function deleteMembership(locale: string, id: string): Promise<ActionResult> {
  if (!z.uuid().safeParse(id).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/memberships/{membership_id}", { params: { path: { tenant_id: ctx.current.id, membership_id: id } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Makes a payment link for the type's price, in the payer's language. */
export async function askMembershipPayment(locale: string, id: string, language: unknown): Promise<ActionResult<{ url: string | null }>> {
  const lang = z.enum(["en", "fr"]).safeParse(language);
  if (!lang.success || !z.uuid().safeParse(id).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "membership.write");
  if (!ctx) return refused;
  if (!can(ctx.current.role, "payment.request")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/memberships/{membership_id}/payment-link", {
      params: { path: { tenant_id: ctx.current.id, membership_id: id } },
      body: { language: lang.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (p) => ({ url: p.checkout_url ?? null }));
  if (result.ok) refresh();
  return result;
}
