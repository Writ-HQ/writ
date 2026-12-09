"use server";

import { refresh } from "next/cache";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import type { PaymentAccount } from "@/lib/payments/payments";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Connecting the workspace's Stripe account (decision 0057). Owners only
// (payment.manage); the API checks it again.

/** A link to Stripe's set-up pages, which come back to Settings → Payments. */
export async function startOnboarding(locale: string): Promise<ActionResult<{ url: string }>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/payment-account/onboarding", { params: { path: { tenant_id: ctx.current.id } }, body: { locale: ctx.locale } }),
  );
  return settle(got, ctx.session, ctx.locale, (o) => ({ url: o.url }));
}

/** Asks Stripe how the account stands now. */
export async function refreshAccount(locale: string): Promise<ActionResult<PaymentAccount>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/payment-account/refresh", { params: { path: { tenant_id: ctx.current.id } } }));
  const result = settle(got, ctx.session, ctx.locale);
  if (result.ok) refresh();
  return result;
}

/** Disconnects the account: no more links; payments made stay on record. */
export async function disconnectAccount(locale: string): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/payment-account", { params: { path: { tenant_id: ctx.current.id } } }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
