import { describe, expect, it } from "vitest";

import { arrived, isOutdated, isRuleCheck, readCheck } from "./compliance";

const suggestion = (body: Record<string, unknown>, created = "2026-12-21T10:00:00Z") => ({
  id: "0193f6f0-0000-7000-8000-000000000001",
  assistant: "compliance_check" as const,
  subject_type: "mailing",
  subject_id: "0193f6f0-0000-7000-8000-000000000002",
  person_id: null,
  status: "pending" as const,
  body,
  decided_by: null,
  decided_at: null,
  expires_at: "2026-12-28T10:00:00Z",
  created_at: created,
});

describe("compliance check", () => {
  it("reads a body and drops findings it does not know", () => {
    const body = readCheck(
      suggestion({
        outcome: "checked",
        mailing_updated_at: "2026-12-21T09:00:00Z",
        language: "fr",
        summary: "Un problème.",
        findings: [
          { check: "partisan", severity: "warning", language: "en", excerpt: "Vote!", explanation: "Non." },
          { check: "invented", severity: "warning", language: null, excerpt: "", explanation: "?" },
          { check: "opt_in", severity: "loud", language: null, excerpt: "", explanation: "" },
          null,
        ],
      }),
    );
    expect(body?.language).toBe("fr");
    expect(body?.findings.map((f) => f.check)).toEqual(["partisan"]);
  });

  it("refuses a body it cannot read", () => {
    expect(readCheck(suggestion({ outcome: "maybe", mailing_updated_at: "x", findings: [] }))).toBeNull();
    expect(readCheck(suggestion({ outcome: "checked", findings: [] }))).toBeNull();
  });

  it("says when the draft changed after the check", () => {
    const body = readCheck(suggestion({ outcome: "checked", mailing_updated_at: "2026-12-21T09:00:00Z", language: "en", summary: "", findings: [] }))!;
    expect(isOutdated(body, "2026-12-21T09:00:00Z")).toBe(false);
    expect(isOutdated(body, "2026-12-21T09:05:00Z")).toBe(true);
  });

  it("waits until a check newer than the request arrives", () => {
    const s = suggestion({}, "2026-12-21T10:00:00Z");
    expect(arrived(s, null)).toBe(true);
    expect(arrived(null, "2026-12-21T10:00:00Z")).toBe(false);
    expect(arrived(s, "2026-12-21T10:00:01Z")).toBe(false);
    expect(arrived(s, "2026-12-21T09:59:59Z")).toBe(true);
  });

  it("knows which checks are Writ's own rules", () => {
    expect(isRuleCheck("opt_in")).toBe(true);
    expect(isRuleCheck("partisan")).toBe(false);
  });
});
