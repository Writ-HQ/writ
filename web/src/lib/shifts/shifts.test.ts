import { describe, expect, it } from "vitest";

import { checkHours, checkShift, hoursAndMinutes, lengthText, nextStatuses, parseLength, placesLeft, shiftForm, shiftLink, shiftTitle, slots, whenFrom, type Shift, type ShiftForm } from "./shifts";

const zone = "America/Toronto";

const form = (change: Partial<ShiftForm> = {}): ShiftForm => ({ ...shiftForm(null, zone, "2026-12-12"), titleEn: "Food bank sorting", ...change });

const shift = {
  id: "0b8f3c1e-5a4d-4e9b-8f00-000000000001",
  title_en: "Food bank sorting",
  title_fr: "Tri à la banque alimentaire",
  description_en: "",
  description_fr: "",
  place: "12 Elm Street",
  starts_at: "2026-12-12T14:00:00Z",
  ends_at: "2026-12-12T17:00:00Z",
  spots: 5,
  taken: 2,
  skill_ids: [],
  public: true,
  public_key: "k3y",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
} satisfies Shift;

describe("slots", () => {
  it("has a week's mornings, afternoons and evenings, Monday first", () => {
    expect(slots).toHaveLength(21);
    expect(slots.slice(0, 4)).toEqual(["mon_morning", "mon_afternoon", "mon_evening", "tue_morning"]);
    expect(slots.at(-1)).toBe("sun_evening");
  });
});

describe("whenFrom", () => {
  it("shows upcoming shifts unless past is asked for", () => {
    expect(whenFrom({})).toBe("upcoming");
    expect(whenFrom({ when: "past" })).toBe("past");
    expect(whenFrom({ when: ["past"] })).toBe("upcoming");
  });
});

describe("shiftTitle", () => {
  it("is in the reader's language, or the other one", () => {
    expect(shiftTitle(shift, "fr")).toBe("Tri à la banque alimentaire");
    expect(shiftTitle({ title_en: "Sorting", title_fr: null }, "fr")).toBe("Sorting");
  });
});

describe("placesLeft", () => {
  it("never goes below none", () => {
    expect(placesLeft(shift)).toBe(3);
    expect(placesLeft({ spots: 2, taken: 3 })).toBe(0);
  });
});

describe("nextStatuses", () => {
  const before = new Date("2026-12-12T13:00:00Z");
  const during = new Date("2026-12-12T15:00:00Z");
  const after = new Date("2026-12-13T00:00:00Z");

  it("only cancels a place before the shift starts", () => {
    expect(nextStatuses("confirmed", shift, before)).toEqual(["cancelled"]);
  });

  it("marks attended or a no-show once it has started", () => {
    expect(nextStatuses("confirmed", shift, during)).toEqual(["attended", "no_show", "cancelled"]);
    expect(nextStatuses("attended", shift, after)).toEqual(["confirmed", "no_show", "cancelled"]);
  });

  it("takes up a cancelled place again only while the shift is not over", () => {
    expect(nextStatuses("cancelled", shift, before)).toEqual(["confirmed"]);
    expect(nextStatuses("cancelled", shift, after)).toEqual(["attended", "no_show"]);
  });
});

describe("parseLength", () => {
  it("reads hours, decimal hours and hours with minutes", () => {
    expect(parseLength("2")).toBe(120);
    expect(parseLength("1.5")).toBe(90);
    expect(parseLength("1,5")).toBe(90);
    expect(parseLength("1:05")).toBe(65);
    expect(parseLength(".25")).toBe(15);
  });

  it("refuses nothing, words and more than a day", () => {
    expect(parseLength("")).toBeNull();
    expect(parseLength("0")).toBeNull();
    expect(parseLength("two")).toBeNull();
    expect(parseLength("24:01")).toBeNull();
    expect(parseLength("25")).toBeNull();
    expect(parseLength("24")).toBe(1440);
  });

  it("writes a length back the way it reads it", () => {
    expect(lengthText(65)).toBe("1:05");
    expect(parseLength(lengthText(1440))).toBe(1440);
    expect(hoursAndMinutes(185)).toEqual({ h: 3, m: 5 });
  });
});

describe("checkShift", () => {
  it("sends the times on the workspace's clock as instants", () => {
    const got = checkShift(form({ date: "2026-12-12", start: "09:00", end: "12:00" }), zone);
    expect(got).toEqual({ ok: true, body: expect.objectContaining({ title_en: "Food bank sorting", title_fr: null, starts_at: "2026-12-12T14:00:00Z", ends_at: "2026-12-12T17:00:00Z", spots: 5, public: false }) });
  });

  it("puts an end no later than the start on the next day", () => {
    const got = checkShift(form({ date: "2026-12-12", start: "22:00", end: "06:00" }), zone);
    expect(got.ok && [got.body.starts_at, got.body.ends_at]).toEqual(["2026-12-13T03:00:00Z", "2026-12-13T11:00:00Z"]);
  });

  it("refuses an end equal to the start", () => {
    expect(checkShift(form({ start: "09:00", end: "09:00" }), zone)).toEqual({ ok: false, problems: { length: true } });
  });

  it("needs a title, a real time and a number of places", () => {
    const got = checkShift(form({ titleEn: " ", date: "2026-02-30", spots: "0" }), zone);
    expect(got).toEqual({ ok: false, problems: { title: true, time: true, spots: true } });
    expect(checkShift(form({ spots: "1001" }), zone)).toEqual({ ok: false, problems: { spots: true } });
    expect(checkShift(form({ place: "a\nb" }), zone)).toEqual({ ok: false, problems: { place: true } });
  });

  it("reads a shift back into the form it was made with", () => {
    const back = shiftForm(shift, zone, "2026-12-01");
    expect(back).toMatchObject({ date: "2026-12-12", start: "09:00", end: "12:00", spots: "5", public: true });
    expect(checkShift(back, zone)).toEqual({ ok: true, body: expect.objectContaining({ starts_at: shift.starts_at, ends_at: shift.ends_at }) });
  });
});

describe("checkHours", () => {
  it("takes a day not after today and a length", () => {
    expect(checkHours({ date: "2026-12-10", length: "2:30", note: " Sorting " }, "2026-12-10")).toEqual({ ok: true, body: { worked_on: "2026-12-10", minutes: 150, note: "Sorting" } });
    expect(checkHours({ date: "2026-12-11", length: "0", note: "" }, "2026-12-10")).toEqual({ ok: false, problems: { date: true, length: true } });
  });
});

describe("shiftLink", () => {
  it("is the shift's page in a language", () => {
    expect(shiftLink("https://app.example.test/", "fr", "aB3")).toBe("https://app.example.test/fr/volunteer/aB3");
  });
});
