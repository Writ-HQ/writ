import { layers, namedFlavor } from "@protomaps/basemaps";
import type { LayerSpecification, StyleSpecification } from "maplibre-gl";

import type { components } from "../api/schema.gen";

// The map page (decision 0075). The basemap's tiles come from Writ's API,
// which reads them from its own file of OpenStreetMap data; the labels'
// glyphs are the web app's own files. The browser asks no other company
// for anything, and a tile's address says only which square of the world
// it is: never who is in it.

export type MapCells = components["schemas"]["MapCells"];
export type MapCell = components["schemas"]["MapCell"];
export type MapHousehold = components["schemas"]["MapHousehold"];
export type MapQuery = components["schemas"]["MapQuery"];
export type ListFilter = components["schemas"]["ListFilter"];
export type DistrictShape = components["schemas"]["DistrictShape"];
export type Box = { west: number; south: number; east: number; north: number };

/** Canada, west, south, east and north: where the map starts without a riding. */
export const CANADA: Box = { west: -141.1, south: 41.6, east: -52.5, north: 83.2 };
/** From this zoom the API returns households and their people rather than counts. */
export const DETAIL_ZOOM = 16;
/** The basemap's deepest tiles; the map draws closer zooms from them. */
export const MAX_TILE_ZOOM = 15;
/** The deepest zoom the map goes to. */
export const MAX_ZOOM = 19;
/** The one font the labels use: the web app has its glyphs (public/map/fonts). */
export const FONT = "Noto Sans Regular";
/** How close the map opens on the people: a town, never one home. */
export const OPENING_ZOOM = 11;
/** The basemap's source in the style. */
export const BASEMAP = "basemap";

/** The address of the basemap's tiles: the API's, with only the square's z, x and y. */
export function tileUrl(apiBase: string): string {
  return `${apiBase.replace(/\/+$/, "")}/v1/map-tiles/{z}/{x}/{y}`;
}

/**
 * The basemap's layers in the reader's language, every label in FONT, and
 * no icons (the web app has no sprite sheet): a label layer keeps its text
 * without its icon (town names, highway numbers, places), and a layer that
 * is only an icon (one-way arrows) is left out.
 */
export function basemapLayers(lang: "en" | "fr"): LayerSpecification[] {
  return layers(BASEMAP, namedFlavor("light"), { lang }).flatMap((l): LayerSpecification[] => {
    if (l.type !== "symbol") return [l];
    const layout = withoutIcon(l.layout ?? {});
    if (!("text-field" in layout)) return [];
    return [{ ...l, layout: { ...layout, "text-font": [FONT] }, paint: withoutIcon(l.paint ?? {}) }];
  });
}

/** A layer's layout or paint without its icon-* properties. */
function withoutIcon<T extends object>(props: T): T {
  return Object.fromEntries(Object.entries(props).filter(([k]) => !k.startsWith("icon-"))) as T;
}

/** The address of MapLibre's worker: the web app's copy, named by its version so a browser never keeps an old one. */
export function workerUrl(origin: string, version: string): string {
  return `${origin.replace(/\/+$/, "")}/map/maplibre-gl-worker.mjs?v=${encodeURIComponent(version)}`;
}

/** The map's style: the basemap from the API and glyphs from origin (this web app). */
export function mapStyle(apiBase: string, origin: string, lang: "en" | "fr"): StyleSpecification {
  return {
    version: 8,
    glyphs: `${origin.replace(/\/+$/, "")}/map/fonts/{fontstack}/{range}.pbf`,
    sources: {
      [BASEMAP]: {
        type: "vector",
        tiles: [tileUrl(apiBase)],
        maxzoom: MAX_TILE_ZOOM,
        attribution: '<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">© OpenStreetMap</a>',
      },
    },
    layers: basemapLayers(lang),
  };
}

/** The part of the map in view as the API takes it: inside the world's edges. */
export function boxOf(b: Box): Box {
  const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));
  const box = { west: clamp(b.west, -180, 180), south: clamp(b.south, -90, 90), east: clamp(b.east, -180, 180), north: clamp(b.north, -90, 90) };
  if (box.east <= box.west) box.east = Math.min(180, box.west + 1e-6);
  if (box.north <= box.south) box.north = Math.min(90, box.south + 1e-6);
  return box;
}

/** The whole zoom the API is asked for. */
export function zoomOf(zoom: number): number {
  return Math.min(22, Math.max(0, Math.floor(zoom)));
}

/** The zoom a riding's outline is fetched for: a few steps, so that zooming does not fetch it again each time. */
export function shapeZoomFor(zoom: number): number {
  if (zoom >= 12) return 14;
  if (zoom >= 8) return 10;
  return 6;
}

/** The box around an outline, or null when it has no points. */
export function boundsOfShape(coordinates: number[][][][]): Box | null {
  let west = Infinity;
  let south = Infinity;
  let east = -Infinity;
  let north = -Infinity;
  for (const polygon of coordinates)
    for (const ring of polygon)
      for (const [lon, lat] of ring) {
        if (lon === undefined || lat === undefined) continue;
        west = Math.min(west, lon);
        east = Math.max(east, lon);
        south = Math.min(south, lat);
        north = Math.max(north, lat);
      }
  return west === Infinity ? null : { west, south, east, north };
}

/** The square of a grid that a count's point is in. The point may be the square's centre, so only the whole square is sure to hold its people. */
export function cellBox(at: { lon: number; lat: number }, grid: number): Box {
  const west = Math.floor(at.lon / grid) * grid;
  const south = Math.floor(at.lat / grid) * grid;
  return boxOf({ west, south, east: west + grid, north: south + grid });
}

/** The box around everyone the answer holds, or null when it holds no one or not all of them. */
export function boundsOfCells(m: MapCells): Box | null {
  if (m.truncated) return null;
  const boxes = m.households.length
    ? m.households.map((h) => ({ west: h.lon, south: h.lat, east: h.lon, north: h.lat }))
    : m.cells.map((c) => cellBox(c, m.grid));
  if (!boxes.length) return null;
  return boxes.reduce((a, b) => ({
    west: Math.min(a.west, b.west),
    south: Math.min(a.south, b.south),
    east: Math.max(a.east, b.east),
    north: Math.max(a.north, b.north),
  }));
}

/** How many households and people the answer counts. */
export function totals(m: MapCells): { households: number; people: number } {
  if (m.households.length) return { households: m.households.length, people: m.households.reduce((n, h) => n + h.people.length, 0) };
  return m.cells.reduce((t, c) => ({ households: t.households + c.households, people: t.people + c.people }), { households: 0, people: 0 });
}

type Point = { type: "Feature"; geometry: { type: "Point"; coordinates: [number, number] }; properties: Record<string, string | number> };
export type Points = { type: "FeatureCollection"; features: Point[] };

/** The cells, or the households, as points to draw: a count each, and a household's id to show its people. No names. */
export function pointsOf(m: MapCells): Points {
  const features: Point[] = m.households.length
    ? m.households.map((h) => ({ type: "Feature", geometry: { type: "Point", coordinates: [h.lon, h.lat] }, properties: { household: h.id, count: h.people.length } }))
    : m.cells.map((c) => ({ type: "Feature", geometry: { type: "Point", coordinates: [c.lon, c.lat] }, properties: { count: c.people } }));
  return { type: "FeatureCollection", features };
}

/** What the map shows: everyone, a saved list's people, people with a tag, or people with open cases. */
export type Showing = { layer: "people"; filter: ListFilter } | { layer: "cases"; cases: NonNullable<MapQuery["cases"]> };

/** The request for a part of the map. */
export function queryOf(box: Box, zoom: number, showing: Showing): MapQuery {
  const b = boxOf(box);
  return showing.layer === "people" ? { ...b, zoom: zoomOf(zoom), layer: "people", people: showing.filter } : { ...b, zoom: zoomOf(zoom), layer: "cases", cases: showing.cases };
}
