import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { allPages } from "../api/pages";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";

type Ctx = InWorkspace & { locale: Locale };

/** The members a task can be for: those who work with people (owners, admins and staff), by user id. */
export async function loadTaskTeam(ctx: Ctx): Promise<{ id: string; name: string }[]> {
  if (!can(ctx.current.role, "member.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? [])
    .filter((m) => can(m.role, "person.write"))
    .map((m) => ({ id: m.user_id, name: m.display_name || m.email || "" }))
    .filter((m) => m.name);
}
