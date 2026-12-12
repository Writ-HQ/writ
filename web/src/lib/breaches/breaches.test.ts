import { describe, expect, it } from "vitest";

import type { components } from "@/lib/api/schema.gen";

import { answers, commissioners, informations, levels, missing, notifiedHows, stepsDone, suggestedCommissioner, suggestion, type Breach } from "./breaches";

type Schemas = components["schemas"];

const base: Breach = {
  id: "b1",
  number: 1,
  title: "Lost laptop",
  status: "open",
  circumstances: "",
  occurred_from: null,
  occurred_to: null,
  discovered_on: "2026-12-11",
  information: [],
  information_notes: "",
  people_count: null,
  people_count_exact: false,
  export: null,
  encrypted: null,
  recovered: null,
  malicious: null,
  sensitivity: null,
  misuse_likelihood: null,
  real_risk: null,
  assessment_notes: "",
  assessed_by: null,
  assessed_at: null,
  steps_taken: "",
  commissioner: null,
  commissioner_reported_on: null,
  people_notified_on: null,
  notified_how: [],
  contact_name: "",
  contact_email: "",
  reported_by: null,
  closed_at: null,
  closed_by: null,
  created_at: "2026-12-11T15:00:00Z",
  updated_at: "2026-12-11T15:00:00Z",
};

describe("missing", () => {
  it("asks for a decision first", () => expect(missing(base)).toEqual(["real_risk"]));
  it("needs nothing more without a real risk", () => expect(missing({ ...base, real_risk: false })).toEqual([]));
  it("needs the reports with a real risk", () => {
    expect(missing({ ...base, real_risk: true })).toEqual(["commissioner", "people_notified_on"]);
    expect(missing({ ...base, real_risk: true, commissioner: "federal", people_notified_on: "2026-12-12" })).toEqual(["commissioner_reported_on"]);
    expect(missing({ ...base, real_risk: true, commissioner: "none", people_notified_on: "2026-12-12" })).toEqual([]);
  });
});

describe("suggestion", () => {
  it("is unsure until both factors are known", () => {
    expect(suggestion(base)).toBe("unsure");
    expect(suggestion({ ...base, sensitivity: "high" })).toBe("unsure");
  });
  it("weighs sensitivity against the likelihood of misuse", () => {
    expect(suggestion({ ...base, sensitivity: "high", misuse_likelihood: "medium" })).toBe("likely");
    expect(suggestion({ ...base, sensitivity: "high", misuse_likelihood: "low" })).toBe("unlikely");
    expect(suggestion({ ...base, sensitivity: "low", misuse_likelihood: "high" })).toBe("unlikely");
    expect(suggestion({ ...base, sensitivity: "medium", misuse_likelihood: "high" })).toBe("likely");
    expect(suggestion({ ...base, sensitivity: "medium", misuse_likelihood: "medium" })).toBe("likely");
    expect(suggestion({ ...base, sensitivity: "low", misuse_likelihood: "low" })).toBe("unlikely");
  });
  it("reads the answers when the factors are not set", () => {
    expect(suggestion({ ...base, information: ["health"], malicious: "yes" })).toBe("likely");
    expect(suggestion({ ...base, information: ["names", "health"], encrypted: "yes" })).toBe("unlikely");
    expect(suggestion({ ...base, information: ["names"], malicious: "yes" })).toBe("unsure");
  });
});

describe("suggestedCommissioner", () => {
  it("follows the province", () => {
    expect(suggestedCommissioner("QC")).toBe("quebec");
    expect(suggestedCommissioner("AB")).toBe("alberta");
    expect(suggestedCommissioner("BC")).toBe("british_columbia");
    expect(suggestedCommissioner("ON")).toBe("federal");
    expect(suggestedCommissioner(null)).toBe("federal");
  });
});

describe("stepsDone", () => {
  it("follows the record", () => {
    expect(stepsDone(base)).toEqual({ details: false, affected: false, assessment: false, notifying: false, close: false });
    const done = stepsDone({ ...base, circumstances: "x", information: ["names"], people_count: 3, real_risk: false, status: "closed" });
    expect(done).toEqual({ details: true, affected: true, assessment: true, notifying: true, close: true });
  });
});

describe("the values", () => {
  it("are every value in the contract", () => {
    const all = <T extends string>(xs: readonly T[], ys: Record<T, true>) => expect([...xs].sort()).toEqual(Object.keys(ys).sort());
    all<Schemas["BreachInformation"]>(informations, {
      names: true, contact_details: true, addresses: true, dates_of_birth: true, case_notes: true, health: true, financial: true,
      government_id: true, donations: true, other: true,
    });
    all<Schemas["BreachAnswer"]>(answers, { yes: true, no: true, unknown: true });
    all<Schemas["BreachLevel"]>(levels, { low: true, medium: true, high: true });
    all<Schemas["BreachCommissioner"]>(commissioners, { federal: true, quebec: true, alberta: true, british_columbia: true, other: true, none: true });
    all<Schemas["BreachNotifiedHow"]>(notifiedHows, { email: true, mail: true, phone: true, in_person: true, public_notice: true });
  });
});
