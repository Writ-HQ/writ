"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { ADDRESSED_TO_MAX, GOAL_MAX, STATEMENT_MAX, TAGS_MAX, TITLE_MAX } from "@/lib/petitions/petitions";
import { hasPetitions } from "@/lib/petitions/server";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Petitions (decision 0068): owners, admins and staff write them
// (petition.write); opening, closing, deleting and removing a signature
// are owners' and admins' (petition.manage). The API checks both again.
// Every change refreshes the page it was made from, except making and
// deleting a petition, after which the page moves on.

async function workspaceFor(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !hasPetitions(ctx)) return { ctx: null, refused: badInput };
  if (!can(ctx.current.role, permission)) return { ctx: null, refused: { ok: false, error: "permission_denied" } as const };
  return { ctx, refused: null };
}

const id = z.uuid();
const title = z.string().min(1).max(TITLE_MAX).nullable();
const statement = z.string().max(STATEMENT_MAX);
const petitionBody = z
  .object({
    title_en: title,
    title_fr: title,
    statement_en: statement,
    statement_fr: statement,
    addressed_to: z.string().max(ADDRESSED_TO_MAX),
    goal: z.number().int().min(1).max(GOAL_MAX).nullable(),
    show_count: z.boolean(),
    ask_postal_code: z.boolean(),
    ask_comment: z.boolean(),
    tag_ids: z.array(id).max(TAGS_MAX),
    closes_at: z.iso.datetime().nullable(),
  })
  .strict()
  .refine((b) => b.title_en !== null || b.title_fr !== null);

/** Writes a petition as a draft; returns its id. */
export async function createPetition(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const b = petitionBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "petition.write");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/petitions", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (p) => ({ id: p.id }));
}

/** Changes a petition. Its text is fixed once anyone has signed (409). */
export async function updatePetition(locale: string, petitionId: string, input: unknown): Promise<ActionResult> {
  const b = petitionBody.safeParse(input);
  if (!b.success || !id.safeParse(petitionId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "petition.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/petitions/{petition_id}", { params: { path: { tenant_id: ctx.current.id, petition_id: petitionId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Opens a petition for signing, or closes it. */
export async function setPetitionOpen(locale: string, petitionId: string, open: unknown): Promise<ActionResult> {
  if (typeof open !== "boolean" || !id.safeParse(petitionId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "petition.manage");
  if (!ctx) return refused;
  const params = { params: { path: { tenant_id: ctx.current.id, petition_id: petitionId } } };
  const got = await callApi(() =>
    open ? ctx.api.POST("/v1/tenants/{tenant_id}/petitions/{petition_id}/open", params) : ctx.api.POST("/v1/tenants/{tenant_id}/petitions/{petition_id}/close", params),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a petition; its page stops working. */
export async function deletePetition(locale: string, petitionId: string): Promise<ActionResult> {
  if (!id.safeParse(petitionId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "petition.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/petitions/{petition_id}", { params: { path: { tenant_id: ctx.current.id, petition_id: petitionId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Removes a signature from the count: a spoof, or at the signer's request. */
export async function removeSignature(locale: string, petitionId: string, signatureId: string): Promise<ActionResult> {
  if (!id.safeParse(petitionId).success || !id.safeParse(signatureId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "petition.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/petitions/{petition_id}/signatures/{signature_id}", {
      params: { path: { tenant_id: ctx.current.id, petition_id: petitionId, signature_id: signatureId } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
