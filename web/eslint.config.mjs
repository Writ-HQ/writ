import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

export default defineConfig([
  ...nextVitals,
  ...nextTs,
  globalIgnores([
    ".next/**",
    "out/**",
    "next-env.d.ts",
    // Generated from openapi/openapi.yaml by `make generate`.
    "src/lib/api/schema.gen.ts",
    // MapLibre's worker, copied from the package by scripts/maplibre-worker.mjs.
    "public/map/maplibre-gl-worker.mjs",
  ]),
]);
