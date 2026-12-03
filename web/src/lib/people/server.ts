import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi, type ApiResult } from "../api/call";
import { allPages } from "../api/pages";
import { redirectForProblem } from "../auth/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { CustomField, SavedList, Tag } from "./people";

// What the contacts screens load besides people: the workspace's tags,
// custom fields and saved lists. Each is empty when the role may not read
// it; a session problem goes to sign in again.

type Ctx = InWorkspace & { locale: Locale };

/** The data, or, for a problem that is not the session's, null for the page to show. */
export function orProblem<T>(result: ApiResult<T>, ctx: Ctx): T | null {
  if (result.ok) return result.data;
  if (result.problem !== "failed" && result.problem !== "unavailable") redirectForProblem(result.problem, ctx.session, ctx.locale);
  return null;
}

export async function loadTags(ctx: Ctx): Promise<Tag[]> {
  if (!can(ctx.current.role, "person.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/tags", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? []).map(({ id, name }) => ({ id, name }));
}

export async function loadFields(ctx: Ctx): Promise<CustomField[]> {
  if (!can(ctx.current.role, "person.read")) return [];
  const got = await allPages((query) =>
    callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/custom-fields", { params: { path: { tenant_id: ctx.current.id }, query } })),
  );
  return orProblem(got, ctx) ?? [];
}

export async function loadLists(ctx: Ctx): Promise<SavedList[]> {
  if (!can(ctx.current.role, "list.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/lists", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? []).map(({ id, name }) => ({ id, name }));
}
