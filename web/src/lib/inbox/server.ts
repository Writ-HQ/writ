import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { allPages } from "../api/pages";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { AutoReplies } from "./auto-replies";
import type { SocialAccount } from "./inbox";

type Ctx = InWorkspace & { locale: Locale };

/** The workspace's Pages and Instagram accounts, connected or not; null if they could not be loaded. */
export async function loadAccounts(ctx: Ctx): Promise<SocialAccount[] | null> {
  if (!can(ctx.current.role, "inbox.read")) return [];
  const got = await allPages((query) =>
    callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/social-accounts", { params: { path: { tenant_id: ctx.current.id }, query } })),
  );
  return orProblem(got, ctx);
}

/** An account's auto-replies (decision 0041); null if they could not be loaded. */
export async function loadAutoReplies(ctx: Ctx, accountId: string): Promise<AutoReplies | null> {
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/social-accounts/{account_id}/auto-replies", {
      params: { path: { tenant_id: ctx.current.id, account_id: accountId } },
    }),
  );
  return orProblem(got, ctx);
}
