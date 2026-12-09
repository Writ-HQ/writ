"use server";

import { refresh } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";
import { isEventType, MAX_DESCRIPTION, MAX_URL, type WebhookEventType } from "@/lib/workspace/webhooks";

// Webhook endpoints' changes (decision 0057). A secret comes back only
// from adding an endpoint or replacing its secret, and goes straight to
// the page that shows it once.

const id = z.uuid();
const values = z.object({
  url: z.string().trim().min(1).max(MAX_URL),
  description: z.string().trim().max(MAX_DESCRIPTION),
  events: z.array(z.string().refine(isEventType)).min(1),
  includePersonalData: z.boolean(),
});
export type WebhookValues = z.input<typeof values>;

async function manager(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  return can(ctx.current.role, "webhook.manage") ? ctx : null;
}

export async function createWebhook(locale: string, input: WebhookValues): Promise<ActionResult<{ id: string; secret: string }>> {
  const ctx = await manager(locale);
  if (!ctx) return { ok: false, error: "permission_denied" };
  const v = values.safeParse(input);
  if (!v.success) return { ok: false, error: "validation_failed", fields: { url: "invalid" } };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/webhooks", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { url: v.data.url, description: v.data.description, events: v.data.events as WebhookEventType[], include_personal_data: v.data.includePersonalData },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (data) => ({ id: data.id, secret: data.secret }));
  if (result.ok) refresh();
  return result;
}

export async function updateWebhook(locale: string, webhookId: string, input: WebhookValues): Promise<ActionResult> {
  const ctx = await manager(locale);
  const key = id.safeParse(webhookId);
  if (!ctx || !key.success) return badInput;
  const v = values.safeParse(input);
  if (!v.success) return { ok: false, error: "validation_failed", fields: { url: "invalid" } };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/webhooks/{webhook_id}", {
      params: { path: { tenant_id: ctx.current.id, webhook_id: key.data } },
      body: { url: v.data.url, description: v.data.description, events: v.data.events as WebhookEventType[], include_personal_data: v.data.includePersonalData },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function pauseWebhook(locale: string, webhookId: string, paused: boolean): Promise<ActionResult> {
  const ctx = await manager(locale);
  const key = id.safeParse(webhookId);
  if (!ctx || !key.success || typeof paused !== "boolean") return badInput;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/webhooks/{webhook_id}", {
      params: { path: { tenant_id: ctx.current.id, webhook_id: key.data } },
      body: { paused },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function testWebhook(locale: string, webhookId: string): Promise<ActionResult> {
  const ctx = await manager(locale);
  const key = id.safeParse(webhookId);
  if (!ctx || !key.success) return badInput;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/webhooks/{webhook_id}/test", { params: { path: { tenant_id: ctx.current.id, webhook_id: key.data } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function rotateWebhookSecret(locale: string, webhookId: string): Promise<ActionResult<{ secret: string }>> {
  const ctx = await manager(locale);
  const key = id.safeParse(webhookId);
  if (!ctx || !key.success) return badInput;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/webhooks/{webhook_id}/secret", { params: { path: { tenant_id: ctx.current.id, webhook_id: key.data } } }),
  );
  return settle(got, ctx.session, ctx.locale, (data) => ({ secret: data.secret }));
}

export async function deleteWebhook(locale: string, webhookId: string): Promise<ActionResult> {
  const ctx = await manager(locale);
  const key = id.safeParse(webhookId);
  if (!ctx || !key.success) return badInput;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/webhooks/{webhook_id}", { params: { path: { tenant_id: ctx.current.id, webhook_id: key.data } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (!result.ok) return result;
  redirect(`/${locale}/app/settings/webhooks`);
}
