import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { dayText, DEFAULT_TIME_ZONE, isTimeZone, timeZones, todayIn } from "./time-zone";

// The web app's list of zones must be the API's. This reads the Go source
// (tenants.TimeZones) and the OpenAPI spec, so changing one without the
// others fails here. The database's CHECK is compared with the Go list in
// api/internal/database/timezone_test.go.
const read = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), "utf8");

function goTimeZones(): string[] {
  const source = read("../../../../api/internal/tenants/tenants.go");
  const block = /var TimeZones = \[\]string\{([^}]*)\}/.exec(source);
  if (!block) throw new Error("no TimeZones in tenants.go");
  return [...block[1]!.matchAll(/"([^"]+)"/g)].map((m) => m[1]!);
}

function contractTimeZones(): string[] {
  const lines = read("../../../../openapi/openapi.yaml").split("\n");
  const start = lines.indexOf("    TimeZone:");
  if (start < 0) throw new Error("no TimeZone schema in openapi.yaml");
  const zones: string[] = [];
  let inEnum = false;
  for (const line of lines.slice(start + 1)) {
    if (/^ {4}\S/.test(line)) break; // the next schema
    if (line === "      enum:") inEnum = true;
    else if (inEnum && line.startsWith("        - ")) zones.push(line.slice("        - ".length));
    else if (inEnum) inEnum = false;
  }
  return zones;
}

describe("time zones", () => {
  it("are the API's: the Go list and the contract's enum", () => {
    const go = goTimeZones();
    expect(go.length).toBeGreaterThan(0);
    expect([...timeZones].sort()).toEqual([...go].sort());
    expect([...timeZones].sort()).toEqual(contractTimeZones().sort());
  });

  it("are Canadian, the default among them", () => {
    expect(timeZones).toHaveLength(11);
    expect(isTimeZone(DEFAULT_TIME_ZONE)).toBe(true);
    expect(isTimeZone("America/Creston")).toBe(true);
    expect(isTimeZone("Europe/Paris")).toBe(false);
    expect(isTimeZone(undefined)).toBe(false);
  });

  it("are all known to the runtime's time zone data", () => {
    for (const zone of timeZones) {
      expect(() => new Intl.DateTimeFormat("en-CA", { timeZone: zone }), zone).not.toThrow();
    }
  });

  it("says what day it is on each clock", () => {
    // 03:30 UTC on 2 December: already the 2nd in Newfoundland, still the 1st elsewhere.
    const now = new Date("2026-12-02T03:30:00Z");
    expect(todayIn("America/St_Johns", now)).toBe("2026-12-02");
    expect(todayIn("America/Halifax", now)).toBe("2026-12-01");
    expect(todayIn("America/Vancouver", now)).toBe("2026-12-01");
  });

  it("keeps standard time all year where the clocks never change", () => {
    // 04:30 UTC in July: midnight-thirty in Toronto (daylight time), but
    // still 23:30 the day before in Atikokan (Eastern standard all year).
    const july = new Date("2026-07-15T04:30:00Z");
    expect(todayIn("America/Toronto", july)).toBe("2026-07-15");
    expect(todayIn("America/Atikokan", july)).toBe("2026-07-14");
    // 03:30 UTC: the 15th in Halifax (UTC-3), the 14th in Blanc-Sablon (UTC-4).
    const night = new Date("2026-07-15T03:30:00Z");
    expect(todayIn("America/Halifax", night)).toBe("2026-07-15");
    expect(todayIn("America/Blanc-Sablon", night)).toBe("2026-07-14");
    // 06:30 UTC: the 15th in Edmonton (UTC-6), the 14th in Creston (UTC-7).
    const late = new Date("2026-07-15T06:30:00Z");
    expect(todayIn("America/Edmonton", late)).toBe("2026-07-15");
    expect(todayIn("America/Creston", late)).toBe("2026-07-14");
  });
});

describe("dayText", () => {
  it("formats the calendar day in UTC, so no time zone moves it", () => {
    let seen: { at: string; options: object } | null = null;
    const text = dayText(
      {
        dateTime: (d, options) => {
          seen = { at: d.toISOString(), options };
          return "ok";
        },
      },
      "2031-01-01",
    );
    expect(text).toBe("ok");
    expect(seen).toEqual({ at: "2031-01-01T12:00:00.000Z", options: { dateStyle: "medium", timeZone: "UTC" } });
  });
});
