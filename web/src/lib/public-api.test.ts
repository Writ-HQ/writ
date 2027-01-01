import { readdirSync, readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

import { addressLines, fieldProblems, paragraphs } from "./public-api";

describe("fieldProblems", () => {
  it("reads each field's first problem and leaves out the rest", () => {
    expect(
      fieldProblems({
        code: "validation_failed",
        message: "",
        request_id: "r",
        details: [
          { field: "email", code: "invalid", message: "" },
          { field: "email", code: "required", message: "" },
          { field: "first_name", code: "required", message: "" },
          { field: "language", code: "invalid", message: "" },
          { code: "invalid", message: "" },
        ],
      }),
    ).toEqual({ email: "invalid", first_name: "required" });
  });

  it("finds nothing without details", () => {
    expect(fieldProblems(undefined)).toEqual({});
    expect(fieldProblems({ code: "not_found", message: "", request_id: "r" })).toEqual({});
  });
});

describe("paragraphs", () => {
  it("splits at blank lines and keeps single line breaks", () => {
    expect(paragraphs("Once a month.\r\n\r\nAbout the riding,\nand nothing else.\n \n")).toEqual([
      "Once a month.",
      "About the riding,\nand nothing else.",
    ]);
    expect(paragraphs(undefined)).toEqual([]);
    expect(paragraphs("  ")).toEqual([]);
  });
});

describe("addressLines", () => {
  it("drops empty lines", () => {
    expect(addressLines("1 Example St\r\n\nOttawa ON  K1A 0A1 ")).toEqual(["1 Example St", "Ottawa ON  K1A 0A1"]);
  });
});

// The API answers the browser only for the paths in its browserPaths
// (api/internal/httpserver/cors.go).
it("the API lets browsers call every path the public pages use", () => {
  const allowed = readFileSync(new URL("../../../api/internal/httpserver/cors.go", import.meta.url), "utf8");
  const pages = new URL("../components/public/", import.meta.url);
  const used = new Set(
    readdirSync(pages)
      .filter((f) => f.endsWith(".tsx") && !f.endsWith(".test.tsx"))
      .flatMap((f) => [...readFileSync(new URL(f, pages), "utf8").matchAll(/"(\/v1\/[a-z/-]+)"/g)].map((m) => m[1])),
  );
  expect(used.size).toBeGreaterThan(10);
  for (const path of used) expect(allowed).toContain(`"${path}":`);
});
