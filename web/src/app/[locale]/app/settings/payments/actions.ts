"use server";

import { refresh } from "next/cache";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_TOKEN, type PaymentAccount } from "@/lib/payments/payments";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Connecting the workspace's own Helcim account (decision 0088): the owner
// pastes an API token from Helcim, which the API checks with Helcim and
// keeps sealed. Owners only (payment.manage); the API checks it again.

/** Connects the account with a Helcim API token, replacing any before it. */
export async function connectAccount(locale: string, token: unknown): Promise<ActionResult<PaymentAccount>> {
  if (typeof token !== "string") return badInput;
  const trimmed = token.trim();
  if (!trimmed || trimmed.length > MAX_TOKEN) return { ok: false, error: "validation_failed", fields: { token: "invalid" } };
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "payment.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/payment-account", { params: { path: { tenant_id: ctx.current.id } }, body: { token: trimmed } }),
  );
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
