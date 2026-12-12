"use server";

import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, done, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import type { DistrictShape, MapCells, MapQuery } from "@/lib/map/map";
import type { District } from "@/lib/places/places";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// The map page's questions (decision 0075). The browser never holds the
// user's token, so it asks for each part of the map through these; the
// filter goes to the API in a request body, never a URL.

const id = z.uuid();
const lon = z.number().finite().min(-180).max(180);
const lat = z.number().finite().min(-90).max(90);
const query = z.object({
  west: lon,
  south: lat,
  east: lon,
  north: lat,
  zoom: z.number().int().min(0).max(22),
  layer: z.enum(["people", "cases"]),
  // The API checks every part of a list filter; here only its shape.
  people: z.record(z.string(), z.unknown()).optional(),
  cases: z
    .object({ status: z.enum(["open", "waiting"]).optional(), topic_id: id.optional(), assignee_id: id.optional() })
    .strict()
    .optional(),
});

/** The people, or the people with open cases, in a part of the map. */
export async function loadMapCells(locale: string, input: MapQuery): Promise<ActionResult<MapCells>> {
  const ctx = await actionWorkspace(locale);
  const parsed = query.safeParse(input);
  if (!ctx || !parsed.success) return badInput;
  if (!can(ctx.current.role, "map.read") || (parsed.data.layer === "cases" && !can(ctx.current.role, "case.read"))) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/map/cells", { params: { path: { tenant_id: ctx.current.id } }, body: parsed.data as MapQuery }),
  );
  return settle(got, ctx.session, ctx.locale, (cells) => cells);
}

/** A riding's outline, simplified for a zoom. */
export async function loadDistrictShape(locale: string, districtId: string, zoom: number): Promise<ActionResult<DistrictShape>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !id.safeParse(districtId).success || !z.number().int().min(0).max(14).safeParse(zoom).success) return badInput;
  if (!can(ctx.current.role, "map.read")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/districts/{district_id}/shape", {
      params: { path: { tenant_id: ctx.current.id, district_id: districtId }, query: { zoom } },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (shape) => shape);
}

/** The riding of a set at a point on the map; null where there is none. */
export async function findDistrictAt(locale: string, setId: string, point: { lon: number; lat: number }): Promise<ActionResult<District | null>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !id.safeParse(setId).success || !lon.safeParse(point?.lon).success || !lat.safeParse(point?.lat).success) return badInput;
  if (!can(ctx.current.role, "map.read")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/district-sets/{set_id}/district-at", {
      params: { path: { tenant_id: ctx.current.id, set_id: setId }, query: { lon: point.lon, lat: point.lat } },
    }),
  );
  if (!got.ok && got.status === 404) return done(null);
  return settle(got, ctx.session, ctx.locale, (d) => d);
}
