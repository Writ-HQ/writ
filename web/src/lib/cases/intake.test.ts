import { describe, expect, it } from "vitest";

import type { components } from "@/lib/api/schema.gen";

import { canApprove, personName, readIntake } from "./intake";

type Suggestion = components["schemas"]["Suggestion"];

const suggestion = (body: Record<string, unknown>): Suggestion => ({
  id: "00000000-0000-4000-8000-000000000001",
  assistant: "intake",
  subject_type: "case_email",
  subject_id: "00000000-0000-4000-8000-000000000002",
  person_id: null,
  status: "pending",
  body,
  decided_by: null,
  decided_at: null,
  expires_at: "2027-01-04T00:00:00Z",
  created_at: "2026-12-21T00:00:00Z",
});

describe("readIntake", () => {
  it("reads an existing person and case", () => {
    const b = readIntake(
      suggestion({
        outcome: "proposed",
        casework: true,
        person: { id: "p1", name: "Alex Example" },
        case: { id: "c1", number: 12, summary: "Hydro bill" },
        reply: { language: "en", text: "Thank you." },
      }),
    );
    expect(b?.case?.number).toBe(12);
    expect(canApprove(b)).toBe(true);
    expect(personName(b!)).toBe("Alex Example");
  });

  it("reads a new person and case", () => {
    const b = readIntake(
      suggestion({
        outcome: "proposed",
        casework: true,
        person: { new: { first_name: "Sam", last_name: "", email: "sam@example.test", phone: "", language: "es" } },
        case: { new: { summary: "Passport", topic_id: null, topic: "", agency: "", due_on: "2027-01-15" } },
        reply: { language: "fr", text: "Merci." },
      }),
    );
    expect(b?.person?.new?.language).toBe("");
    expect(b?.case?.new?.due_on).toBe("2027-01-15");
    expect(personName(b!)).toBe("Sam");
    expect(b?.reply?.language).toBe("fr");
  });

  it("has nothing to approve when it is not casework or could not be read", () => {
    const thanks = readIntake(suggestion({ outcome: "proposed", casework: false, reason: "A thank-you." }));
    expect(thanks?.reason).toBe("A thank-you.");
    expect(canApprove(thanks)).toBe(false);
    expect(canApprove(readIntake(suggestion({ outcome: "failed" })))).toBe(false);
  });

  it("refuses a body it cannot read", () => {
    expect(readIntake(suggestion({ outcome: "made_up" }))).toBeNull();
    expect(readIntake(suggestion({ outcome: "proposed", casework: true, person: { id: "p1" } }))).toBeNull();
    expect(readIntake(suggestion({ outcome: "proposed", casework: true, person: {}, case: { id: "c1", number: 1 } }))).toBeNull();
  });
});
