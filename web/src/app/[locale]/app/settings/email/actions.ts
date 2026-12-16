"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import type { MailboxValues } from "@/lib/workspace/mailbox";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Connecting and disconnecting one's own mailbox (decision 0086). The
// password goes straight to the API, which tests it before saving; it is
// never logged here or sent back.

const values = z.object({
  address: z.string().trim().min(1).max(254),
  displayName: z.string().trim().max(100),
  host: z.string().trim().min(1).max(253),
  port: z.union([z.literal(465), z.literal(587)]),
  username: z.string().trim().min(1).max(254),
  password: z.string().min(1).max(1000),
});

async function member(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  return can(ctx.current.role, "mailbox.manage_own") ? ctx : null;
}

export async function connectMailbox(locale: string, input: MailboxValues): Promise<ActionResult> {
  const ctx = await member(locale);
  if (!ctx) return { ok: false, error: "permission_denied" };
  const v = values.safeParse(input);
  if (!v.success) {
    const fields: Record<string, "invalid"> = {};
    for (const issue of v.error.issues) fields[String(issue.path[0])] = "invalid";
    return { ok: false, error: "validation_failed", fields };
  }
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/mailbox", {
      params: { path: { tenant_id: ctx.current.id } },
      body: {
        address: v.data.address,
        display_name: v.data.displayName,
        host: v.data.host,
        port: v.data.port,
        username: v.data.username,
        password: v.data.password,
      },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function disconnectMailbox(locale: string): Promise<ActionResult> {
  const ctx = await member(locale);
  if (!ctx) return badInput;
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/mailbox", { params: { path: { tenant_id: ctx.current.id } } }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
