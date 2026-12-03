import { describe, expect, it } from "vitest";

import { fromWallClock, isFuture, toWallClock } from "./time";

const POST_TIME_ZONE = "America/Toronto";

// Daylight saving time in 2026: Ontario's clocks go forward at 2 a.m. on
// 8 March and back at 2 a.m. on 1 November.

describe("fromWallClock", () => {
  it("sends Eastern time as UTC, standard and daylight", () => {
    expect(fromWallClock({ date: "2026-01-15", time: "09:30" })).toBe("2026-01-15T14:30:00Z");
    expect(fromWallClock({ date: "2026-07-01", time: "09:30" })).toBe("2026-07-01T13:30:00Z");
  });

  it("crosses the change to daylight time", () => {
    expect(fromWallClock({ date: "2026-03-07", time: "18:00" })).toBe("2026-03-07T23:00:00Z");
    expect(fromWallClock({ date: "2026-03-08", time: "01:59" })).toBe("2026-03-08T06:59:00Z");
    expect(fromWallClock({ date: "2026-03-08", time: "03:00" })).toBe("2026-03-08T07:00:00Z");
    expect(fromWallClock({ date: "2026-03-08", time: "18:00" })).toBe("2026-03-08T22:00:00Z");
  });

  it("refuses a time the clocks skip", () => {
    expect(fromWallClock({ date: "2026-03-08", time: "02:00" })).toBeNull();
    expect(fromWallClock({ date: "2026-03-08", time: "02:30" })).toBeNull();
  });

  it("takes the first of a time that happens twice", () => {
    // 1:30 a.m. EDT, not the 1:30 a.m. EST an hour later.
    expect(fromWallClock({ date: "2026-11-01", time: "01:30" })).toBe("2026-11-01T05:30:00Z");
    expect(fromWallClock({ date: "2026-11-01", time: "02:00" })).toBe("2026-11-01T07:00:00Z");
    expect(fromWallClock({ date: "2026-11-02", time: "09:00" })).toBe("2026-11-02T14:00:00Z");
  });

  it("works in another zone", () => {
    expect(fromWallClock({ date: "2026-07-01", time: "09:30" }, "America/Vancouver")).toBe("2026-07-01T16:30:00Z");
    expect(fromWallClock({ date: "2026-07-01", time: "09:30" }, "America/Halifax")).toBe("2026-07-01T12:30:00Z");
    // Saskatchewan keeps the same time all year.
    expect(fromWallClock({ date: "2026-03-08", time: "02:30" }, "America/Regina")).toBe("2026-03-08T08:30:00Z");
  });

  it("refuses what is not a day and a time", () => {
    expect(fromWallClock({ date: "2026-11-31", time: "09:00" })).toBeNull();
    expect(fromWallClock({ date: "2026-12-01", time: "24:00" })).toBeNull();
    expect(fromWallClock({ date: "", time: "09:00" })).toBeNull();
    expect(fromWallClock({ date: "2026-12-01", time: "9:00" })).toBeNull();
  });
});

describe("toWallClock", () => {
  it("shows an instant on the zone's clock, either side of a change", () => {
    expect(toWallClock("2026-03-08T06:59:00Z")).toEqual({ date: "2026-03-08", time: "01:59" });
    expect(toWallClock("2026-03-08T07:00:00Z")).toEqual({ date: "2026-03-08", time: "03:00" });
    expect(toWallClock("2026-11-01T05:30:00Z")).toEqual({ date: "2026-11-01", time: "01:30" });
    expect(toWallClock("2026-11-01T06:30:00Z")).toEqual({ date: "2026-11-01", time: "01:30" });
    expect(toWallClock("2026-12-03T04:30:00Z")).toEqual({ date: "2026-12-02", time: "23:30" });
  });

  it("goes there and back for every quarter hour across both changes", () => {
    for (const day of ["2026-03-07", "2026-03-08", "2026-03-09", "2026-10-31", "2026-11-01", "2026-11-02"]) {
      for (let m = 0; m < 24 * 60; m += 15) {
        const wall = { date: day, time: `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}` };
        const iso = fromWallClock(wall, POST_TIME_ZONE);
        if (iso === null) {
          expect(day).toBe("2026-03-08");
          expect(wall.time.startsWith("02:")).toBe(true);
          continue;
        }
        expect(toWallClock(iso, POST_TIME_ZONE)).toEqual(wall);
      }
    }
  });

  it("gives null for what is not a time", () => {
    expect(toWallClock("soon")).toBeNull();
  });
});

// Newfoundland is half an hour off the other zones (UTC-3:30, -2:30 in
// daylight time) and changes at 2 a.m. its own time, on the same days as
// Ontario. Saskatchewan (Regina) is on UTC-6 all year.
describe("Newfoundland and Saskatchewan", () => {
  const NL = "America/St_Johns";
  const SK = "America/Regina";

  it("sends Newfoundland time as UTC on the half hour, standard and daylight", () => {
    expect(fromWallClock({ date: "2026-01-15", time: "09:00" }, NL)).toBe("2026-01-15T12:30:00Z");
    expect(fromWallClock({ date: "2026-07-01", time: "09:00" }, NL)).toBe("2026-07-01T11:30:00Z");
    expect(toWallClock("2026-01-15T12:30:00Z", NL)).toEqual({ date: "2026-01-15", time: "09:00" });
    // 02:45 UTC on 2 December is 23:15 on the 1st in St. John's; an hour later, the 2nd.
    expect(toWallClock("2026-12-02T02:45:00Z", NL)).toEqual({ date: "2026-12-01", time: "23:15" });
    expect(toWallClock("2026-12-02T03:45:00Z", NL)).toEqual({ date: "2026-12-02", time: "00:15" });
  });

  it("skips Newfoundland's 2 a.m. hour in March and takes the first of the repeated one in November", () => {
    expect(fromWallClock({ date: "2026-03-08", time: "01:59" }, NL)).toBe("2026-03-08T05:29:00Z");
    expect(fromWallClock({ date: "2026-03-08", time: "02:30" }, NL)).toBeNull();
    expect(fromWallClock({ date: "2026-03-08", time: "03:00" }, NL)).toBe("2026-03-08T05:30:00Z");
    // 1:30 a.m. NDT (UTC-2:30), not the 1:30 a.m. NST an hour later.
    expect(fromWallClock({ date: "2026-11-01", time: "01:30" }, NL)).toBe("2026-11-01T04:00:00Z");
    expect(toWallClock("2026-11-01T05:00:00Z", NL)).toEqual({ date: "2026-11-01", time: "01:30" });
  });

  it("keeps Saskatchewan on the same offset through both of Ontario's changes", () => {
    for (const date of ["2026-03-07", "2026-03-08", "2026-03-09", "2026-10-31", "2026-11-01", "2026-11-02"]) {
      expect(fromWallClock({ date, time: "02:30" }, SK)).toBe(`${date}T08:30:00Z`);
    }
    expect(fromWallClock({ date: "2026-07-01", time: "09:30" }, SK)).toBe("2026-07-01T15:30:00Z");
    expect(toWallClock("2026-11-01T05:59:00Z", SK)).toEqual({ date: "2026-10-31", time: "23:59" });
  });

  it("goes there and back for every quarter hour across both changes", () => {
    for (const zone of [NL, SK]) {
      for (const day of ["2026-03-07", "2026-03-08", "2026-03-09", "2026-10-31", "2026-11-01", "2026-11-02"]) {
        for (let m = 0; m < 24 * 60; m += 15) {
          const wall = { date: day, time: `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}` };
          const iso = fromWallClock(wall, zone);
          if (iso === null) {
            expect(zone).toBe(NL);
            expect(day).toBe("2026-03-08");
            expect(wall.time.startsWith("02:")).toBe(true);
            continue;
          }
          expect(toWallClock(iso, zone)).toEqual(wall);
        }
      }
    }
  });
});

describe("isFuture", () => {
  const now = new Date("2026-12-03T15:00:00Z");
  it("leaves a minute's margin", () => {
    expect(isFuture("2026-12-03T15:02:00Z", now)).toBe(true);
    expect(isFuture("2026-12-03T15:00:30Z", now)).toBe(false);
    expect(isFuture("2026-12-03T14:00:00Z", now)).toBe(false);
    expect(isFuture("nope", now)).toBe(false);
  });
});
