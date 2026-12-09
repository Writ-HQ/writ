"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_AUTO_REPLY } from "@/lib/inbox/auto-replies";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Saving a Page's or Instagram account's auto-replies (decision 0041).
// Owners and admins (social.manage); the API checks it again. The texts go
// to the API and nowhere else.

const texts = z.object({ en: z.string().max(MAX_AUTO_REPLY * 2), fr: z.string().max(MAX_AUTO_REPLY * 2) }).strict();
const clock = z.string().regex(/^([01][0-9]|2[0-3]):[0-5][0-9]$/);
const body = z
  .object({
    instant_on: z.boolean(),
    instant: texts,
    away_on: z.boolean(),
    away: texts,
    hours: z.object({ days: z.array(z.number().int().min(1).max(7)).max(7), opens: clock, closes: clock }).strict(),
  })
  .strict();

/** Replaces an account's auto-replies. */
export async function saveAutoReplies(locale: string, accountId: string, input: unknown): Promise<ActionResult> {
  const b = body.safeParse(input);
  if (!z.uuid().safeParse(accountId).success || !b.success) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "social.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/social-accounts/{account_id}/auto-replies", {
      params: { path: { tenant_id: ctx.current.id, account_id: accountId } },
      body: b.data,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
