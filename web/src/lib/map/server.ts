import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { allPages } from "../api/pages";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { ListFilter } from "./map";

type Ctx = InWorkspace & { locale: Locale };

/** A saved list as the map shows it: its people, by its filter. */
export type MapList = { id: string; name: string; filter: ListFilter };

/** The workspace's saved lists with their filters, for the map's choice of whom to show. */
export async function loadMapLists(ctx: Ctx): Promise<MapList[]> {
  if (!can(ctx.current.role, "list.read")) return [];
  const got = await allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/lists", { params: { path: { tenant_id: ctx.current.id }, query } })));
  return (orProblem(got, ctx) ?? []).map(({ id, name, filter }) => ({ id, name, filter }));
}
