import { describe, expect, it } from "vitest";

import { fromForm, MAX_AUTO_REPLY, preview, toForm, type AutoReplies, type AutoReplyForm } from "./auto-replies";

const saved: AutoReplies = {
  account_id: "0192f0c4-a1b2-7c3d-8e4f-5a6b7c8d9e0f",
  instant_on: true,
  instant: { en: "Thanks for writing.", fr: "Merci de votre message." },
  away_on: false,
  away: { en: "", fr: "" },
  hours: { days: [5, 1, 3], opens: "09:00", closes: "17:00" },
  updated_by: null,
  updated_at: null,
};

describe("auto-reply form", () => {
  it("reads the saved settings, days in order", () => {
    const f = toForm(saved);
    expect(f.days).toEqual([1, 3, 5]);
    expect(f.instantFr).toBe("Merci de votre message.");
  });

  it("makes the request, trimmed, with days once each", () => {
    const got = fromForm({ ...toForm(saved), instantEn: "  Thanks.  ", days: [3, 1, 3, 9] });
    expect(got).toEqual({
      ok: true,
      body: {
        instant_on: true,
        instant: { en: "Thanks.", fr: "Merci de votre message." },
        away_on: false,
        away: { en: "", fr: "" },
        hours: { days: [1, 3], opens: "09:00", closes: "17:00" },
      },
    });
  });

  const base: AutoReplyForm = toForm(saved);
  it.each<[string, Partial<AutoReplyForm>, string]>([
    ["instant on without text", { instantEn: " ", instantFr: "" }, "instantText"],
    ["away on without text", { awayOn: true }, "awayText"],
    ["too long", { awayFr: "a".repeat(MAX_AUTO_REPLY + 1) }, "tooLong"],
    ["not a time", { opens: "9:00" }, "time"],
    ["closes before opens", { opens: "18:00", closes: "09:00" }, "hoursOrder"],
    ["opens at closes", { opens: "09:00", closes: "09:00" }, "hoursOrder"],
  ])("refuses %s", (_name, change, problem) => {
    expect(fromForm({ ...base, ...change })).toEqual({ ok: false, problem });
  });

  it("allows an office with no days: always closed", () => {
    expect(fromForm({ ...base, days: [] }).ok).toBe(true);
  });
});

describe("preview", () => {
  it("puts English first, then French", () => {
    expect(preview(" Thanks. ", "Merci.")).toBe("Thanks.\n\nMerci.");
  });
  it("shows one language alone", () => {
    expect(preview("", "Merci.")).toBe("Merci.");
  });
});
