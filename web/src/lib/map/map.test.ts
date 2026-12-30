import { describe, expect, it } from "vitest";

import { basemapLayers, boundsOfCells, boundsOfShape, boxOf, cellBox, FONT, mapStyle, pointsOf, queryOf, shapeZoomFor, tileUrl, totals, workerUrl, zoomOf, type MapCells } from "./map";

const API = "https://api.example.test";
const WEB = "https://app.example.test";

describe("the basemap asks no one but Writ", () => {
  it("asks the API for a tile by its square alone", () => {
    expect(tileUrl(API)).toBe("https://api.example.test/v1/map-tiles/{z}/{x}/{y}");
    expect(tileUrl(`${API}/`)).toBe("https://api.example.test/v1/map-tiles/{z}/{x}/{y}");
    expect(tileUrl(API)).not.toContain("?");
  });

  it("loads tiles from the API and glyphs from the web app, and nothing else", () => {
    const style = mapStyle(API, WEB, "en");
    expect(Object.keys(style.sources)).toEqual(["basemap"]);
    expect(style.sources.basemap).toMatchObject({ type: "vector", tiles: [tileUrl(API)] });
    expect(style.glyphs).toBe("https://app.example.test/map/fonts/{fontstack}/{range}.pbf");
    expect(style.sprite).toBeUndefined();
    // Every address in the style is the API's or the web app's, except the
    // credit's link to OpenStreetMap's licence page, which nothing loads.
    const urls = JSON.stringify(style).match(/https?:\/\/[^"'\s<>\\]+/g) ?? [];
    for (const url of urls) {
      if (url.startsWith(API) || url.startsWith(WEB)) continue;
      expect(url).toBe("https://www.openstreetmap.org/copyright");
    }
  });

  it("runs MapLibre's worker from the web app's own copy", () => {
    expect(workerUrl(`${WEB}/`, "6.22.0")).toBe("https://app.example.test/map/maplibre-gl-worker.mjs?v=6.22.0");
  });

  it("labels in the one font the web app has, with no icons", () => {
    for (const lang of ["en", "fr"] as const) {
      const ls = basemapLayers(lang);
      expect(ls.length).toBeGreaterThan(20);
      // Town names, places and highway numbers keep their text without their icon.
      expect(ls.map((l) => l.id)).toEqual(expect.arrayContaining(["places_locality", "pois", "roads_shields"]));
      expect(ls.map((l) => l.id)).not.toContain("roads_oneway");
      expect(JSON.stringify(ls)).not.toMatch(/"icon-/);
      for (const l of ls) {
        if ("layout" in l && l.layout) {
          expect(l.layout).not.toHaveProperty("icon-image");
          if (l.type === "symbol" && "text-font" in l.layout) expect(l.layout["text-font"]).toEqual([FONT]);
        }
      }
    }
  });
});

describe("asking for a part of the map", () => {
  it("keeps the box inside the world", () => {
    expect(boxOf({ west: -200, south: -95, east: 200, north: 95 })).toEqual({ west: -180, south: -90, east: 180, north: 90 });
    const flat = boxOf({ west: 10, south: 5, east: 10, north: 5 });
    expect(flat.east).toBeGreaterThan(flat.west);
    expect(flat.north).toBeGreaterThan(flat.south);
  });

  it("asks for whole zooms the API takes", () => {
    expect(zoomOf(15.7)).toBe(15);
    expect(zoomOf(-1)).toBe(0);
    expect(zoomOf(30)).toBe(22);
  });

  it("fetches a riding's outline at a few zooms only", () => {
    expect([3, 7, 8, 11, 12, 19].map(shapeZoomFor)).toEqual([6, 6, 10, 10, 14, 14]);
  });

  it("sends the people filter or the cases filter, not both", () => {
    const box = { west: -76, south: 45, east: -75, north: 46 };
    expect(queryOf(box, 8.4, { layer: "people", filter: { tag_ids: ["t"] } })).toEqual({ ...box, zoom: 8, layer: "people", people: { tag_ids: ["t"] } });
    expect(queryOf(box, 9, { layer: "cases", cases: { status: "open" } })).toEqual({ ...box, zoom: 9, layer: "cases", cases: { status: "open" } });
  });
});

describe("drawing the answer", () => {
  const cells: MapCells = {
    grid: 0.1,
    truncated: false,
    households: [],
    cells: [
      { lon: -75.65, lat: 45.45, households: 2, people: 3 },
      { lon: -75.25, lat: 45.85, households: 1, people: 1 },
    ],
  };
  const close: MapCells = {
    grid: 0,
    truncated: false,
    cells: [],
    households: [{ id: "h1", lon: -75.7, lat: 45.42, people: [{ id: "p1", name: "Alex Tremblay" }, { id: "p2", name: "Sam Tremblay" }] }],
  };

  it("counts people and households", () => {
    expect(totals(cells)).toEqual({ households: 3, people: 4 });
    expect(totals(close)).toEqual({ households: 1, people: 2 });
  });

  it("draws counts, and households by id, without names", () => {
    expect(pointsOf(cells).features.map((f) => f.properties)).toEqual([{ count: 3 }, { count: 1 }]);
    const points = pointsOf(close);
    expect(points.features[0]?.properties).toEqual({ household: "h1", count: 2 });
    expect(JSON.stringify(points)).not.toContain("Tremblay");
  });

  it("finds the box around an outline", () => {
    expect(
      boundsOfShape([
        [
          [
            [-76, 45],
            [-75, 45],
            [-75, 46],
            [-76, 45],
          ],
        ],
      ]),
    ).toEqual({ west: -76, south: 45, east: -75, north: 46 });
    expect(boundsOfShape([])).toBeNull();
  });

  it("finds the whole square a count is for, from its centre or from its people's average", () => {
    const ottawa = { lon: -75.7, lat: 45.42 };
    for (const at of [{ lon: -73.125, lat: 50.625 }, ottawa]) {
      const box = cellBox(at, 11.25);
      expect(box).toEqual({ west: -78.75, south: 45, east: -67.5, north: 56.25 });
      expect(ottawa.lon > box.west && ottawa.lon < box.east && ottawa.lat > box.south && ottawa.lat < box.north).toBe(true);
    }
  });

  it("finds the box around everyone, unless it was not told of everyone", () => {
    const box = boundsOfCells(cells);
    expect(box?.west).toBeCloseTo(-75.7);
    expect(box?.south).toBeCloseTo(45.4);
    expect(box?.east).toBeCloseTo(-75.2);
    expect(box?.north).toBeCloseTo(45.9);
    expect(boundsOfCells(close)).toEqual({ west: -75.7, south: 45.42, east: -75.7, north: 45.42 });
    expect(boundsOfCells({ ...cells, truncated: true })).toBeNull();
    expect(boundsOfCells({ ...cells, cells: [] })).toBeNull();
  });
});
