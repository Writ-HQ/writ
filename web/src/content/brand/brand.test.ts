import { existsSync, readFileSync } from "node:fs";
import path from "node:path";

import { describe, expect, it } from "vitest";

import { bestText, contrast, CORE, KIT, LOGOS, rgb, SKIES, SOCIAL } from "./brand";

const root = process.cwd();
const css = readFileSync(path.join(root, "src/app/globals.css"), "utf8").toLowerCase();

describe("brand", () => {
  it("offers only files that exist", () => {
    for (const name of [KIT.file, ...Object.values(LOGOS), ...SOCIAL.map((s) => s.file)]) {
      expect(existsSync(path.join(root, "public/brand", name)), name).toBe(true);
    }
  });

  it("gives each social picture's real size", () => {
    for (const s of SOCIAL) {
      const png = readFileSync(path.join(root, "public/brand", s.file));
      expect([png.readUInt32BE(16), png.readUInt32BE(20)], s.file).toEqual([s.width, s.height]);
    }
  });

  it("shows the site's own colours", () => {
    for (const { key, hex } of CORE) expect(css).toContain(`--color-${key}: ${hex.toLowerCase()};`);
    for (const { hex } of SKIES) {
      const inCss = css.includes(hex.toLowerCase()) || css.includes(`rgb(${rgb(hex).join(" ")})`);
      expect(inCss, hex).toBe(true);
    }
  });

  it("counts contrast as WCAG does", () => {
    expect(contrast("#000000", "#FFFFFF")).toBeCloseTo(21);
    expect(contrast("#777777", "#FFFFFF")).toBeCloseTo(4.48, 2);
    expect(bestText("#000000").text).toBe("#FFFFFF");
    expect(bestText("#AFD7ED").text).toBe("#000000");
  });
});
