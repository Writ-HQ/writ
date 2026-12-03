import { describe, expect, it } from "vitest";

import { DEFAULT_TIME_ZONE, isTimeZone, timeZones, todayIn } from "./time-zone";

describe("time zones", () => {
  it("are eight Canadian zones, the default among them", () => {
    expect(timeZones).toHaveLength(8);
    expect(isTimeZone(DEFAULT_TIME_ZONE)).toBe(true);
    expect(isTimeZone("Europe/Paris")).toBe(false);
    expect(isTimeZone(undefined)).toBe(false);
  });

  it("says what day it is on each clock", () => {
    // 03:30 UTC on 2 December: already the 2nd in Newfoundland, still the 1st elsewhere.
    const now = new Date("2026-12-02T03:30:00Z");
    expect(todayIn("America/St_Johns", now)).toBe("2026-12-02");
    expect(todayIn("America/Halifax", now)).toBe("2026-12-01");
    expect(todayIn("America/Vancouver", now)).toBe("2026-12-01");
  });
});
