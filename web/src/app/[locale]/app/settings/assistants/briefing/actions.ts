"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// The weekly briefing (decision 0097): owners and admins write one now,
// change it, send it to the owners, or put it away.

const id = z.uuid();
const edits = z
  .object({
    headline: z.string().trim().max(200),
    themes: z.array(z.object({ theme: z.string().trim().min(1).max(120), cases: z.number().int().min(1) })).max(5),
    solved: z.array(z.string().trim().min(1).max(200)).max(5),
  })
  .strict();

async function withManage(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, "assist.manage")) return "denied" as const;
  return ctx;
}

const denied = { ok: false, error: "permission_denied" } as const;

export async function writeBriefing(locale: string): Promise<ActionResult<string>> {
  const ctx = await withManage(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/briefing", { params: { path: { tenant_id: ctx.current.id } } }));
  return settle(got, ctx.session, ctx.locale, (q) => q.requested_at);
}

export async function sendBriefing(locale: string, suggestionId: string, changes: z.input<typeof edits>): Promise<ActionResult> {
  const parsed = edits.safeParse(changes);
  if (!id.safeParse(suggestionId).success || !parsed.success) return badInput;
  const ctx = await withManage(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/approve", {
      params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } },
      body: parsed.data,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function dismissBriefing(locale: string, suggestionId: string): Promise<ActionResult> {
  if (!id.safeParse(suggestionId).success) return badInput;
  const ctx = await withManage(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/dismiss", { params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
