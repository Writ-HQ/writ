import { describe, expect, it } from "vitest";

import type { components } from "@/lib/api/schema.gen";

import { hasAIText, readBriefing } from "./briefing";

type Suggestion = components["schemas"]["Suggestion"];

const suggestion = (body: Record<string, unknown>): Suggestion => ({
  id: "00000000-0000-4000-8000-000000000001",
  assistant: "briefing",
  subject_type: "week",
  subject_id: "00000000-0000-4000-8000-000000000002",
  person_id: null,
  status: "pending",
  body,
  decided_by: null,
  decided_at: null,
  expires_at: "2026-12-28T00:00:00Z",
  created_at: "2026-12-21T12:00:00Z",
});

describe("readBriefing", () => {
  it("reads a briefing and drops what does not fit", () => {
    const b = readBriefing(
      suggestion({
        outcome: "prepared",
        week_of: "2026-12-21",
        language: "fr",
        counts: { opened: 3, opened_last: -1, closed: 1, closed_last: 0, open: 2, waiting: 1, overdue: "x" },
        topics: [{ topic: "Passeports", cases: 2 }, { topic: "", cases: 1 }, "nonsense"],
        headline: "Une semaine chargée.",
        themes: [{ theme: "Retards", cases: 2 }, { theme: "", cases: 3 }, { theme: "Zéro", cases: 0 }],
        solved: ["Réglé.", " ", 5],
      }),
    );
    expect(b?.counts).toEqual({ opened: 3, opened_last: 0, closed: 1, closed_last: 0, open: 2, waiting: 1, overdue: 0 });
    expect(b?.topics).toHaveLength(2);
    expect(b?.themes).toEqual([
      { theme: "Retards", cases: 2 },
      { theme: "Zéro", cases: 1 },
    ]);
    expect(b?.solved).toEqual(["Réglé."]);
    expect(b && hasAIText(b)).toBe(true);
  });

  it("reads counts alone", () => {
    const b = readBriefing(suggestion({ outcome: "over_allowance", week_of: "2026-12-21", language: "en", counts: { opened: 0 } }));
    expect(b && hasAIText(b)).toBe(false);
  });

  it("refuses a body it cannot read", () => {
    expect(readBriefing(suggestion({ outcome: "made_up", week_of: "2026-12-21", counts: {} }))).toBeNull();
    expect(readBriefing(suggestion({ outcome: "prepared", counts: {} }))).toBeNull();
  });
});
