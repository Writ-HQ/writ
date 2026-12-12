// Copies MapLibre's worker into public/map before `next dev` and `next
// build` (decision 0075). MapLibre finds its worker next to its own file,
// which bundling moves, so the map names this copy with setWorkerUrl. The
// copy is made from the installed package each time, so it always matches
// it, and git ignores it.
import { copyFileSync, mkdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const web = join(dirname(fileURLToPath(import.meta.url)), "..");
const from = fileURLToPath(import.meta.resolve("maplibre-gl/dist/maplibre-gl-worker.mjs"));
const to = join(web, "public", "map", "maplibre-gl-worker.mjs");
mkdirSync(dirname(to), { recursive: true });
copyFileSync(from, to);
