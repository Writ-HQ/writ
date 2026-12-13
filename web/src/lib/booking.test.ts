import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { CAL_ELEMENT_ID, CAL_EMBED_SCRIPT, CAL_LINK, CAL_ORIGIN, calendarSettings } from "./booking";

describe("booking a demo", () => {
  it("loads Cal.com's embed over https from Cal.com itself", () => {
    expect(CAL_ORIGIN).toBe("https://app.cal.com");
    expect(CAL_EMBED_SCRIPT.startsWith(`${CAL_ORIGIN}/`)).toBe(true);
  });

  it("draws the event into the page's calendar element", () => {
    const { inline, ui } = calendarSettings();
    expect(inline.elementOrSelector).toBe(`#${CAL_ELEMENT_ID}`);
    expect(inline.calLink).toBe(CAL_LINK);
    expect(CAL_LINK).toMatch(/^[\w-]+\/[\w-]+$/);
    expect(ui.theme).toBe("light");
  });

  it("sends every See a demo button in the header to the booking page", () => {
    const header = readFileSync(join(__dirname, "../components/landing/header.tsx"), "utf8");
    const demoButtons = header.match(/<Pill[^>]*>\s*\{t\("demo"\)\}/g) ?? [];
    expect(demoButtons.length).toBeGreaterThan(0);
    for (const button of demoButtons) expect(button).toContain('href="/demo"');
  });
});
