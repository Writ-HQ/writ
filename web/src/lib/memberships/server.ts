import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Membership, MembershipFilters, MembershipType } from "./memberships";
import { LIST_PAGE } from "../paging";

type Ctx = InWorkspace & { locale: Locale };

/** Whether the workspace has memberships at all: its kind's pack (decision 0048). */
export function hasMemberships(ctx: InWorkspace): boolean {
  return ctx.current.packs.includes("nonprofit");
}

/** Whether the caller sees memberships: the pack and membership.read. */
export function readsMemberships(ctx: InWorkspace): boolean {
  return hasMemberships(ctx) && can(ctx.current.role, "membership.read");
}

/** Every type, archived ones last; null if they could not be loaded. */
export async function loadTypes(ctx: Ctx): Promise<MembershipType[] | null> {
  if (!readsMemberships(ctx)) return null;
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/membership-types", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx)?.data ?? null;
}

/** A page of memberships, newest first, filtered; null if they could not be loaded. */
export async function loadMemberships(
  ctx: Ctx,
  opts: Partial<MembershipFilters> & { personId?: string; cursor?: string; limit?: number } = {},
): Promise<{ data: Membership[]; next: string | null } | null> {
  if (!readsMemberships(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/memberships", {
      params: {
        path: { tenant_id: ctx.current.id },
        query: {
          limit: opts.limit ?? LIST_PAGE,
          ...(opts.status ? { status: opts.status } : {}),
          ...(opts.type ? { type_id: opts.type } : {}),
          ...(opts.personId ? { person_id: opts.personId } : {}),
          ...(opts.cursor ? { cursor: opts.cursor } : {}),
        },
      },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}
