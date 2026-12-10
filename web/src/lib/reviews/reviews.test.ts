import { describe, expect, it } from "vitest";

import { parseDecision, REVIEW_NOTE_MAX } from "./reviews";

const tenant = "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f";
const mailing = "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e10";

describe("parseDecision", () => {
  it("takes the ids, with or without a note", () => {
    expect(parseDecision(tenant, mailing)).toEqual({ tenant_id: tenant, mailing_id: mailing });
    expect(parseDecision(tenant, mailing, "  Remove the purchased list.  ")).toEqual({
      tenant_id: tenant,
      mailing_id: mailing,
      note: "Remove the purchased list.",
    });
  });
  it("leaves an empty note out", () => {
    expect(parseDecision(tenant, mailing, "   ")).toEqual({ tenant_id: tenant, mailing_id: mailing });
  });
  it("refuses what is not an id, and a note that is too long", () => {
    expect(parseDecision("not-an-id", mailing)).toBeNull();
    expect(parseDecision(tenant, 42)).toBeNull();
    expect(parseDecision(tenant, mailing, "x".repeat(REVIEW_NOTE_MAX + 1))).toBeNull();
    expect(parseDecision(tenant, mailing, "x".repeat(REVIEW_NOTE_MAX))).not.toBeNull();
    expect(parseDecision(tenant, mailing, { note: "x" })).toBeNull();
  });
});
