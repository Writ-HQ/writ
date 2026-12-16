"use server";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import type { BillingAccount, BillingCheckout, BillingPlan } from "@/lib/billing/billing";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Paying for Writ through Helcim (decision 0087). Owners only
// (billing.manage); the API checks it again. A card check opens Helcim's
// form in the browser; finishing it hands the API the transaction id,
// which the API reads back from Helcim before acting on it.

const isPlan = (plan: unknown): plan is BillingPlan => plan === "monthly" || plan === "yearly";
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const transaction = /^[A-Za-z0-9_-]{1,64}$/;

async function owner(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return { ctx: null, refused: badInput } as const;
  if (!can(ctx.current.role, "billing.manage")) return { ctx: null, refused: { ok: false, error: "permission_denied" } as const };
  return { ctx, refused: null } as const;
}

/** A card check to subscribe to the plan. */
export async function startCheckout(locale: string, plan: BillingPlan): Promise<ActionResult<BillingCheckout>> {
  if (!isPlan(plan)) return badInput;
  const { ctx, refused } = await owner(locale);
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/checkout", { params: { path: { tenant_id: ctx.current.id } }, body: { plan, locale: ctx.locale } }),
  );
  return settle(got, ctx.session, ctx.locale);
}

/** A card check to change the card Writ charges. */
export async function startCardChange(locale: string): Promise<ActionResult<BillingCheckout>> {
  const { ctx, refused } = await owner(locale);
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/card", { params: { path: { tenant_id: ctx.current.id } }, body: { locale: ctx.locale } }),
  );
  return settle(got, ctx.session, ctx.locale);
}

/** Finishes a card check with the transaction Helcim's form posted. */
export async function finishCheckout(locale: string, checkoutId: string, transactionId: string): Promise<ActionResult<BillingAccount>> {
  if (!uuid.test(checkoutId) || !transaction.test(transactionId)) return badInput;
  const { ctx, refused } = await owner(locale);
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/checkouts/{checkout_id}/finish", {
      params: { path: { tenant_id: ctx.current.id, checkout_id: checkoutId } },
      body: { transaction_id: transactionId },
    }),
  );
  return settle(got, ctx.session, ctx.locale);
}

/** Moves the subscription to the other plan from the next billing date. */
export async function switchPlan(locale: string, plan: BillingPlan): Promise<ActionResult<BillingAccount>> {
  if (!isPlan(plan)) return badInput;
  const { ctx, refused } = await owner(locale);
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/billing/plan", { params: { path: { tenant_id: ctx.current.id } }, body: { plan } }),
  );
  return settle(got, ctx.session, ctx.locale);
}

/** Cancels the subscription; the workspace stays on for the time paid. */
export async function cancelSubscription(locale: string): Promise<ActionResult<BillingAccount>> {
  const { ctx, refused } = await owner(locale);
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/billing/cancel", { params: { path: { tenant_id: ctx.current.id } } }));
  return settle(got, ctx.session, ctx.locale);
}
