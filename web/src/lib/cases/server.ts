import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { allPages } from "../api/pages";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Teammate, Topic } from "./cases";

type Ctx = InWorkspace & { locale: Locale };

/** The workspace's case topics, in the API's order. */
export async function loadTopics(ctx: Ctx): Promise<Topic[]> {
  if (!can(ctx.current.role, "case.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/case-topics", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? []).map(({ id, name }) => ({ id, name }));
}

/**
 * The members who work on cases (owners, admins and staff): who a case can
 * be assigned to, and how history names people. Keyed by user id.
 */
export async function loadCaseTeam(ctx: Ctx): Promise<Teammate[]> {
  if (!can(ctx.current.role, "member.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? [])
    .filter((m) => can(m.role, "case.write"))
    .map((m) => ({ id: m.user_id, name: m.display_name || m.email || "" }))
    .filter((m) => m.name);
}
