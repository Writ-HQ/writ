import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Payment, PaymentAccount } from "./payments";
import { LIST_PAGE } from "../paging";

type Ctx = InWorkspace & { locale: Locale };

/** Whether the workspace takes payments at all: its kind's pack (decision 0048). */
export function takesPayments(ctx: InWorkspace): boolean {
  return ctx.current.packs.includes("payments");
}

/** The workspace's Helcim account; null if it could not be loaded. */
export async function loadPaymentAccount(ctx: Ctx): Promise<PaymentAccount | null> {
  if (!takesPayments(ctx) || !can(ctx.current.role, "payment.read")) return null;
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/payment-account", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx);
}

/** A page of payments, newest first, perhaps one person's; null if they could not be loaded. */
export async function loadPayments(ctx: Ctx, opts: { cursor?: string; personId?: string; limit?: number } = {}): Promise<{ data: Payment[]; next: string | null } | null> {
  if (!takesPayments(ctx) || !can(ctx.current.role, "payment.read")) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/payments", {
      params: {
        path: { tenant_id: ctx.current.id },
        query: { limit: opts.limit ?? LIST_PAGE, ...(opts.cursor ? { cursor: opts.cursor } : {}), ...(opts.personId ? { person_id: opts.personId } : {}) },
      },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}
