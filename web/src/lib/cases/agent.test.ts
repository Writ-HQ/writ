import { describe, expect, it } from "vitest";

import type { components } from "@/lib/api/schema.gen";

import { readStep } from "./agent";

type Suggestion = components["schemas"]["Suggestion"];

const suggestion = (body: Record<string, unknown>): Suggestion => ({
  id: "0190c0de-0000-7000-8000-000000000001",
  assistant: "case_agent",
  subject_type: "case",
  subject_id: "0190c0de-0000-7000-8000-000000000002",
  person_id: null,
  status: "pending",
  body,
  decided_by: null,
  decided_at: null,
  expires_at: "2027-01-04T00:00:00Z",
  created_at: "2026-12-21T00:00:00Z",
});

describe("readStep", () => {
  it("reads an email to an agency", () => {
    const s = readStep(
      suggestion({
        outcome: "proposed",
        step: "agency_enquiry",
        reason: "Consent is in.",
        case_number: 7,
        email: { to: "desk@example.test", agency_id: "a1", agency: "Passport Program", language: "en", subject: "File", text: "Hello." },
      }),
    );
    expect(s?.email?.agency).toBe("Passport Program");
    expect(s?.case_number).toBe(7);
  });

  it("reads a recorded reply", () => {
    const s = readStep(suggestion({ outcome: "proposed", step: "record_reply", reason: "r", note: "Approved.", status: "waiting", due_on: "2027-01-05" }));
    expect(s).toMatchObject({ note: "Approved.", status: "waiting", due_on: "2027-01-05" });
  });

  it("refuses what it cannot read", () => {
    expect(readStep(suggestion({ outcome: "proposed", step: "phone_them", reason: "r" }))).toBeNull();
    expect(readStep(suggestion({ outcome: "proposed", step: "update_person", reason: "r", email: { language: "de", subject: "s", text: "t" } }))).toBeNull();
    expect(readStep(suggestion({ outcome: "proposed", step: "close_case", reason: "r" }))).toBeNull();
    expect(readStep(suggestion({ outcome: "failed" }))).toBeNull();
  });
});
