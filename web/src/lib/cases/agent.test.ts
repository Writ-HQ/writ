import { describe, expect, it } from "vitest";

import type { components } from "@/lib/api/schema.gen";

import { factsToCheck, readStep } from "./agent";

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

  it("reads consent found in an email", () => {
    const consent = { email_id: "e1", quote: "You have my permission.", received_on: "2026-12-23" };
    expect(readStep(suggestion({ outcome: "proposed", step: "record_consent", reason: "r", consent }))?.consent).toEqual(consent);
    expect(readStep(suggestion({ outcome: "proposed", step: "record_consent", reason: "r" }))).toBeNull();
    expect(readStep(suggestion({ outcome: "proposed", step: "record_consent", reason: "r", consent: { ...consent, quote: "" } }))).toBeNull();
  });

  it("refuses what it cannot read", () => {
    expect(readStep(suggestion({ outcome: "proposed", step: "phone_them", reason: "r" }))).toBeNull();
    expect(readStep(suggestion({ outcome: "proposed", step: "update_person", reason: "r", email: { language: "de", subject: "s", text: "t" } }))).toBeNull();
    expect(readStep(suggestion({ outcome: "proposed", step: "close_case", reason: "r" }))).toBeNull();
    expect(readStep(suggestion({ outcome: "failed" }))).toBeNull();
  });
});

describe("factsToCheck", () => {
  it("finds the sentences with a date or an amount", () => {
    expect(factsToCheck("Hello Walter,\n\nWe have an answer. The payments will be deposited on January 5, 2027. You will get $1,250.40 in all. Call us any time.\n\nThe office")).toEqual([
      "The payments will be deposited on January 5, 2027.",
      "You will get $1,250.40 in all.",
    ]);
  });

  it("finds them in French", () => {
    expect(factsToCheck("Bonjour,\nLe dépôt se fera le 5 janvier 2027. Vous recevrez 1 250,40 $. Merci.\nÀ remettre le 1er août.")).toEqual([
      "Le dépôt se fera le 5 janvier 2027.",
      "Vous recevrez 1 250,40 $.",
      "À remettre le 1er août.",
    ]);
  });

  it("finds none in plain words", () => {
    expect(factsToCheck("You may call 3 people. We march on. Your file 20 is open.")).toEqual([]);
  });
});
