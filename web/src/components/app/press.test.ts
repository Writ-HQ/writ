import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

// Every button shrinks a little while pressed. <button>s get it from the
// global rule; links styled as buttons get it from the class "press",
// which the shared button styles carry.

const read = (path: string) => readFileSync(join(process.cwd(), "src", path), "utf8");

describe("press effect", () => {
  it("is on the shared button styles", () => {
    expect(read("components/app/button.tsx")).toMatch(/buttonStyles = cva\(\s*"press /);
    expect(read("components/ui/pill.tsx")).toContain("const classes = `press ");
    const auth = read("components/auth/styles.ts");
    expect(auth).toMatch(/primaryButton =\s*"press /);
    expect(auth).toMatch(/secondaryButton =\s*"press /);
    expect(read("components/public/public-page.tsx")).toMatch(/buttonStyle =\s*"press /);
  });

  it("is a global rule that scales buttons while active, and not for reduced motion", () => {
    const css = read("app/globals.css");
    const rule = css.slice(css.indexOf(":where(button,"));
    expect(rule).toContain(".press");
    expect(rule).toMatch(/:active:not\(:disabled[^)]*\)\)\s*\{\s*scale: 0\.97;/);
    expect(rule).toMatch(/prefers-reduced-motion: reduce\)\s*\{[^}]*\{\s*scale: none;/);
  });
});
