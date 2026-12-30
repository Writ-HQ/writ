"use client";

import "maplibre-gl/dist/maplibre-gl.css";

import type { GeoJSONSource, Map as MapLibreMap, MapLayerMouseEvent, MapMouseEvent } from "maplibre-gl";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { findDistrictAt, loadDistrictShape, loadMapCells } from "@/app/[locale]/app/map/actions";
import { Select } from "@/components/app/field";
import {
  boundsOfCells,
  boundsOfShape,
  CANADA,
  cellBox,
  FONT,
  MAX_ZOOM,
  OPENING_ZOOM,
  mapStyle,
  pointsOf,
  queryOf,
  shapeZoomFor,
  totals,
  type Box,
  workerUrl,
  type MapHousehold,
  type Showing,
} from "@/lib/map/map";
import type { MapList } from "@/lib/map/server";
import { districtName, type District, type PlacedDistrict } from "@/lib/places/places";

type Named = { id: string; name: string };

type Props = {
  apiBase: string;
  riding: PlacedDistrict | null;
  /** The set clicking the map looks a riding up in; null without boundaries. */
  lookupSet: string | null;
  lists: MapList[];
  tags: Named[];
  topics: Named[];
  /** Whether the role sees cases. */
  cases: boolean;
  /** The signed-in user's id, for "assigned to me". */
  me: string;
};

type Summary = { households: number; people: number; truncated: boolean; close: boolean };

const INK = "#111827";
const RIDING = "#1d4ed8";

// The map page's map (decision 0075). The browser loads the basemap's
// tiles from the API and asks for people through server actions; names
// reach it only up close, for the household someone selects.
export function MapView({ apiBase, riding, lookupSet, lists, tags, topics, cases, me }: Props) {
  const t = useTranslations("App.map");
  const locale = useLocale() === "fr" ? "fr" : "en";
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<MapLibreMap | null>(null);

  const [show, setShow] = useState("everyone");
  const [status, setStatus] = useState<"" | "open" | "waiting">("");
  const [topic, setTopic] = useState("");
  const [mine, setMine] = useState(false);
  const [heat, setHeat] = useState(false);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [failed, setFailed] = useState(false);
  const [noBasemap, setNoBasemap] = useState(false);
  const [here, setHere] = useState<District | null | undefined>(undefined);

  // What the map shows now, read by its event handlers.
  const showing = useRef<Showing>({ layer: "people", filter: {} });
  const refresh = useRef<() => void>(() => {});

  useEffect(() => {
    let cancelled = false;
    let map: MapLibreMap | null = null;
    let seq = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let shapeZoom = -1;
    const households = new Map<string, MapHousehold>();
    // The size of the squares drawn now.
    let grid = 0;
    // Without a riding the map opens on the people: closer with each
    // answer, whose squares are finer, until it stops getting closer or
    // the reader moves the map.
    let opening = !riding;

    void import("maplibre-gl").then(({ Map: MapLibre, NavigationControl, Popup, setWorkerUrl, getVersion }) => {
      if (cancelled || !container.current) return;
      // Bundling moves MapLibre away from its worker: use the copy the web
      // app serves (scripts/maplibre-worker.mjs).
      setWorkerUrl(workerUrl(window.location.origin, getVersion()));
      const start = CANADA;
      map = new MapLibre({
        container: container.current,
        style: mapStyle(apiBase, window.location.origin, locale),
        bounds: [start.west, start.south, start.east, start.north],
        maxZoom: MAX_ZOOM,
        attributionControl: { compact: true },
        dragRotate: false,
        pitchWithRotate: false,
      });
      mapRef.current = map;
      map.addControl(new NavigationControl({ showCompass: false }), "top-right");
      map.on("error", (e) => {
        if ("sourceId" in e && e.sourceId === "basemap") setNoBasemap(true);
      });

      const loadShape = async (zoom: number) => {
        if (!riding || !map) return;
        const z = shapeZoomFor(zoom);
        if (z === shapeZoom) return;
        shapeZoom = z;
        const got = await loadDistrictShape(locale, riding.id, z);
        if (!got.ok || cancelled || !map) return;
        (map.getSource("riding") as GeoJSONSource | undefined)?.setData({
          type: "Feature",
          geometry: { type: "MultiPolygon", coordinates: got.data.coordinates },
          properties: {},
        });
        return got.data.coordinates;
      };

      const load = async () => {
        if (!map) return;
        const mine = ++seq;
        const b = map.getBounds();
        const box: Box = { west: b.getWest(), south: b.getSouth(), east: b.getEast(), north: b.getNorth() };
        const zoom = map.getZoom();
        void loadShape(zoom);
        const got = await loadMapCells(locale, queryOf(box, zoom, showing.current));
        if (cancelled || mine !== seq || !map) return;
        if (!got.ok) {
          setFailed(true);
          return;
        }
        setFailed(false);
        households.clear();
        for (const h of got.data.households) households.set(h.id, h);
        (map.getSource("points") as GeoJSONSource | undefined)?.setData(pointsOf(got.data));
        grid = got.data.grid;
        if (opening) {
          const around = boundsOfCells(got.data);
          const camera = around ? map.cameraForBounds([around.west, around.south, around.east, around.north], { padding: 40, maxZoom: OPENING_ZOOM }) : undefined;
          if (camera?.zoom !== undefined && camera.zoom > zoom + 0.5) map.jumpTo(camera);
          else opening = false;
        }
        setSummary({ ...totals(got.data), truncated: got.data.truncated, close: got.data.households.length > 0 || got.data.grid === 0 });
      };
      refresh.current = () => {
        clearTimeout(timer);
        timer = setTimeout(() => void load(), 250);
      };

      map.on("load", async () => {
        if (!map) return;
        map.addSource("riding", { type: "geojson", data: { type: "FeatureCollection", features: [] } });
        map.addSource("points", { type: "geojson", data: { type: "FeatureCollection", features: [] } });
        map.addLayer({ id: "riding-fill", type: "fill", source: "riding", paint: { "fill-color": RIDING, "fill-opacity": 0.05 } });
        map.addLayer({ id: "riding-line", type: "line", source: "riding", paint: { "line-color": RIDING, "line-width": 2 } });
        map.addLayer({
          id: "points-heat",
          type: "heatmap",
          source: "points",
          layout: { visibility: "none" },
          paint: {
            "heatmap-weight": ["interpolate", ["linear"], ["get", "count"], 0, 0, 50, 1],
            "heatmap-radius": 30,
            "heatmap-opacity": 0.75,
          },
        });
        map.addLayer({
          id: "points-circle",
          type: "circle",
          source: "points",
          paint: {
            "circle-color": INK,
            "circle-opacity": 0.82,
            "circle-radius": ["step", ["get", "count"], 9, 10, 13, 100, 17, 1000, 22],
            "circle-stroke-color": "#ffffff",
            "circle-stroke-width": 1.5,
          },
        });
        map.addLayer({
          id: "points-count",
          type: "symbol",
          source: "points",
          layout: { "text-field": ["to-string", ["get", "count"]], "text-font": [FONT], "text-size": 11.5, "text-allow-overlap": true },
          paint: { "text-color": "#ffffff" },
        });

        map.on("mouseenter", "points-circle", () => map && (map.getCanvas().style.cursor = "pointer"));
        map.on("mouseleave", "points-circle", () => map && (map.getCanvas().style.cursor = ""));
        map.on("click", "points-circle", (e: MapLayerMouseEvent) => {
          const f = e.features?.[0];
          if (!f || !map || f.geometry.type !== "Point") return;
          const at = f.geometry.coordinates as [number, number];
          const id = f.properties?.household as string | undefined;
          const h = id ? households.get(id) : undefined;
          if (!h) {
            // A square: go closer, keeping all of it in view, because its
            // people may be anywhere in it.
            if (grid === 0) return;
            const box = cellBox({ lon: at[0], lat: at[1] }, grid);
            map.fitBounds([box.west, box.south, box.east, box.north], { padding: 20 });
            return;
          }
          new Popup({ closeButton: true, maxWidth: "280px" }).setLngLat(at).setDOMContent(householdCard(h, t, locale)).addTo(map);
        });
        map.on("click", async (e: MapMouseEvent) => {
          if (!map || !lookupSet) return;
          if (map.queryRenderedFeatures(e.point, { layers: ["points-circle"] }).length) return;
          const got = await findDistrictAt(locale, lookupSet, { lon: e.lngLat.lng, lat: e.lngLat.lat });
          if (!cancelled && got.ok) setHere(got.data);
        });
        map.on("moveend", () => refresh.current());
        map.on("movestart", (e) => {
          if (e.originalEvent) opening = false;
        });

        const outline = await loadShape(6);
        const bounds = outline ? boundsOfShape(outline) : null;
        if (bounds && map) map.fitBounds([bounds.west, bounds.south, bounds.east, bounds.north], { padding: 40, duration: 0 });
        refresh.current();
      });
    });

    return () => {
      cancelled = true;
      clearTimeout(timer);
      map?.remove();
      mapRef.current = null;
    };
    // The map is made once; what it shows is read through refs.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Changing whom to show asks again for what is in view.
  useEffect(() => {
    showing.current = showingOf(show, status, topic, mine, me, lists);
    refresh.current();
  }, [show, status, topic, mine, me, lists]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map?.getLayer("points-heat")) return;
    map.setLayoutProperty("points-heat", "visibility", heat ? "visible" : "none");
    for (const id of ["points-circle", "points-count"]) map.setLayoutProperty(id, "visibility", heat ? "none" : "visible");
  }, [heat]);

  const caseLayer = show === "cases";
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end gap-3">
        <label className="flex min-w-[220px] flex-col gap-1 text-[14px] text-muted">
          {t("show")}
          <Select value={show} onChange={(e) => setShow(e.target.value)}>
            <option value="everyone">{t("everyone")}</option>
            {cases && <option value="cases">{t("openCases")}</option>}
            {lists.length > 0 && (
              <optgroup label={t("lists")}>
                {lists.map((l) => (
                  <option key={l.id} value={`list:${l.id}`}>
                    {l.name}
                  </option>
                ))}
              </optgroup>
            )}
            {tags.length > 0 && (
              <optgroup label={t("tags")}>
                {tags.map((tag) => (
                  <option key={tag.id} value={`tag:${tag.id}`}>
                    {tag.name}
                  </option>
                ))}
              </optgroup>
            )}
          </Select>
        </label>
        {caseLayer && (
          <>
            <label className="flex flex-col gap-1 text-[14px] text-muted">
              {t("status")}
              <Select value={status} onChange={(e) => setStatus(e.target.value as "" | "open" | "waiting")}>
                <option value="">{t("anyStatus")}</option>
                <option value="open">{t("statusOpen")}</option>
                <option value="waiting">{t("statusWaiting")}</option>
              </Select>
            </label>
            {topics.length > 0 && (
              <label className="flex flex-col gap-1 text-[14px] text-muted">
                {t("topic")}
                <Select value={topic} onChange={(e) => setTopic(e.target.value)}>
                  <option value="">{t("anyTopic")}</option>
                  {topics.map((tp) => (
                    <option key={tp.id} value={tp.id}>
                      {tp.name}
                    </option>
                  ))}
                </Select>
              </label>
            )}
            <label className="flex items-center gap-2 pb-2.5 text-[15px]">
              <input type="checkbox" className="size-4 accent-ink" checked={mine} onChange={(e) => setMine(e.target.checked)} />
              {t("mine")}
            </label>
          </>
        )}
        <fieldset className="ml-auto flex items-center gap-1 rounded-lg border border-line p-1 text-[14.5px]">
          <legend className="sr-only">{t("display")}</legend>
          {[false, true].map((h) => (
            <label key={String(h)} className={`cursor-pointer rounded-md px-2.5 py-1 ${heat === h ? "bg-ink text-white" : "text-ink/80 hover:bg-panel"}`}>
              <input type="radio" name="map-display" className="sr-only" checked={heat === h} onChange={() => setHeat(h)} />
              {h ? t("heat") : t("counts")}
            </label>
          ))}
        </fieldset>
      </div>

      <div ref={container} role="region" aria-label={t("label")} data-lenis-prevent="" className="h-[68vh] min-h-[420px] w-full overflow-hidden rounded-xl border border-line bg-panel" />

      <div className="flex flex-col gap-1 text-[14.5px]" aria-live="polite">
        {failed ? (
          <p className="text-bad">{t("error")}</p>
        ) : summary ? (
          <p>
            {t("inView", { people: summary.people, households: summary.households })}
            {summary.truncated && ` ${t("truncated")}`}
          </p>
        ) : null}
        <p className="text-muted">{summary?.close ? t("closeHint") : t("countsHint")}</p>
        {here !== undefined && <p>{here ? t("here", { riding: districtName(here, locale) }) : t("hereNone")}</p>}
        {riding && <p className="text-muted">{t("riding", { riding: districtName(riding, locale) })}</p>}
        {!lookupSet && <p className="text-muted">{t("noBoundaries")}</p>}
        {noBasemap && <p className="text-muted">{t("noBasemap")}</p>}
        <p className="text-[13.5px] text-muted">{t("postalNote")}</p>
      </div>
    </div>
  );
}

/** Whom the map shows, from the page's choices. */
export function showingOf(show: string, status: "" | "open" | "waiting", topic: string, mine: boolean, me: string, lists: MapList[]): Showing {
  if (show === "cases") {
    return { layer: "cases", cases: { ...(status ? { status } : {}), ...(topic ? { topic_id: topic } : {}), ...(mine ? { assignee_id: me } : {}) } };
  }
  if (show.startsWith("list:")) {
    const list = lists.find((l) => `list:${l.id}` === show);
    return { layer: "people", filter: list?.filter ?? {} };
  }
  if (show.startsWith("tag:")) return { layer: "people", filter: { tag_ids: [show.slice(4)] } };
  return { layer: "people", filter: {} };
}

/** A household's people, as links to their pages, built without HTML strings. */
function householdCard(h: MapHousehold, t: ReturnType<typeof useTranslations<"App.map">>, locale: string): HTMLElement {
  const root = document.createElement("div");
  root.className = "text-[14.5px]";
  const heading = document.createElement("p");
  heading.className = "mb-1 font-medium";
  heading.textContent = t("household", { count: h.people.length });
  root.append(heading);
  const list = document.createElement("ul");
  for (const p of h.people) {
    const item = document.createElement("li");
    const link = document.createElement("a");
    link.href = `/${locale}/app/contacts/${encodeURIComponent(p.id)}`;
    link.className = "underline underline-offset-2";
    link.textContent = p.name || t("unnamed");
    item.append(link);
    list.append(item);
  }
  root.append(list);
  return root;
}
