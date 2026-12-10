"use server";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import type { BillingPlan } from "@/lib/billing/billing";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Paying for Writ (decision 0065). Owners only (billing.manage); the API
// checks it again. Both answer a link to Stripe's own pages, which send
// the owner back to Settings → Billing.

/** A link to Stripe Checkout for the plan. */
export async function startCheckout(locale: string, plan: BillingPlan): Promise<ActionResult<{ url: string }>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || (plan !== "monthly" && plan !== "yearly")) return badInput;
  if (!can(ctx.current.role, "billing.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/checkout", { params: { path: { tenant_id: ctx.current.id } }, body: { plan, locale: ctx.locale } }),
  );
  return settle(got, ctx.session, ctx.locale, (o) => ({ url: o.url }));
}

/** A link to Stripe's customer portal: card, plan, invoices, cancelling. */
export async function openPortal(locale: string): Promise<ActionResult<{ url: string }>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "billing.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/portal", { params: { path: { tenant_id: ctx.current.id } }, body: { locale: ctx.locale } }),
  );
  return settle(got, ctx.session, ctx.locale, (o) => ({ url: o.url }));
}
