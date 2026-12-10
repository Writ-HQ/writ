import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { BillingAccount } from "./billing";

type Ctx = InWorkspace & { locale: Locale };

/** The workspace's subscription to Writ, for owners; null if it could not be loaded. */
export async function loadBilling(ctx: Ctx): Promise<BillingAccount | null> {
  if (!can(ctx.current.role, "billing.manage")) return null;
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/billing", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx);
}
