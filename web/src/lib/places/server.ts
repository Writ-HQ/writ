import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import { districtName, type District, type DistrictSet, type HouseholdPlace, type PlacedDistrict } from "./places";

type Ctx = InWorkspace & { locale: Locale };

/** The workspace's riding: null when none is chosen, undefined when it could not be loaded. */
export async function loadRiding(ctx: Ctx): Promise<PlacedDistrict | null | undefined> {
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/riding", { params: { path: { tenant_id: ctx.current.id } } }));
  const setting = orProblem(got, ctx);
  return setting ? (setting.riding ?? null) : undefined;
}

/** The sets of electoral boundaries Writ has loaded; empty for a role that cannot see them or when they could not be loaded. */
export async function loadDistrictSets(ctx: Ctx): Promise<DistrictSet[]> {
  if (!can(ctx.current.role, "person.read")) return [];
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/district-sets", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx)?.data ?? [];
}

/** How a household was placed and its ridings; null when it could not be loaded. */
export async function loadHouseholdPlace(ctx: Ctx, householdId: string): Promise<HouseholdPlace | null> {
  if (!can(ctx.current.role, "person.read")) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/households/{household_id}/place", { params: { path: { tenant_id: ctx.current.id, household_id: householdId } } }),
  );
  return orProblem(got, ctx);
}

/**
 * The ridings a list may be limited to: those of the workspace's own
 * riding's set, or of the newest federal set when it has none. Empty when
 * Writ has no boundaries.
 */
export async function loadListRidings(ctx: Ctx): Promise<District[]> {
  if (!can(ctx.current.role, "person.read")) return [];
  const [riding, sets] = await Promise.all([loadRiding(ctx), loadDistrictSets(ctx)]);
  const setId = riding?.set.id ?? sets.filter((s) => s.level === "federal").sort((a, b) => b.effective_on.localeCompare(a.effective_on))[0]?.id;
  if (!setId) return [];
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/district-sets/{set_id}/districts", { params: { path: { tenant_id: ctx.current.id, set_id: setId } } }),
  );
  return orProblem(got, ctx)?.data ?? [];
}

/** Riding names by id, in the reader's language, for describing lists. */
export function ridingNames(ridings: readonly District[], locale: string): Map<string, string> {
  return new Map(ridings.map((d) => [d.id, districtName(d, locale)]));
}
