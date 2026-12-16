"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_CENTS, MAX_DESCRIPTION, MIN_CENTS } from "@/lib/payments/payments";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Asking for a payment (decisions 0057, 0088 and 0089): a link to Writ's
// pay page, where people pay once or every month through the workspace's
// Helcim account, for anyone or for one person; and stopping monthly
// payments. Owners, admins and staff (payment.request); the API checks it
// again.

const body = z
  .object({
    amount_cents: z.number().int().min(MIN_CENTS).max(MAX_CENTS),
    kind: z.enum(["one_off", "monthly"]),
    description: z.string().min(1).max(MAX_DESCRIPTION),
    person_id: z.uuid().optional(),
    language: z.enum(["en", "fr"]).optional(),
  })
  .strict();

/** Makes a payment link; returns it with its payment's id. */
export async function requestPayment(locale: string, input: unknown): Promise<ActionResult<{ id: string; url: string | null }>> {
  const b = body.safeParse(input);
  if (!b.success) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.request")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/payments", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  const result = settle(got, ctx.session, ctx.locale, (p) => ({ id: p.id, url: p.checkout_url ?? null }));
  if (result.ok) refresh();
  return result;
}

/** Stops a payment's monthly payments, from any of its months. */
export async function stopMonthly(locale: string, paymentId: string): Promise<ActionResult<null>> {
  if (!z.uuid().safeParse(paymentId).success) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.request")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/payments/{payment_id}/stop", { params: { path: { tenant_id: ctx.current.id, payment_id: paymentId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
