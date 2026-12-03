import { describe, expect, it } from "vitest";

import { caseToForm, changeLines, createBody, emptyCase, filtersFrom, listQuery, updateBody, type Case } from "./cases";

const T1 = "11111111-1111-4111-8111-111111111111";
const U1 = "22222222-2222-4222-8222-222222222222";

describe("filters", () => {
  it("defaults to cases not closed", () => {
    const f = filtersFrom({});
    expect(f.status).toBe("active");
    expect(listQuery(f, U1)).toEqual({ limit: 50, closed: false });
  });

  it("reads known values and ignores the rest", () => {
    const f = filtersFrom({ status: "waiting", topic: T1, assignee: "me", attention: "1", after: "c2" });
    expect(listQuery(f, U1)).toEqual({ limit: 50, cursor: "c2", status: "waiting", topic_id: T1, assignee_id: U1, needs_attention: true });
    expect(filtersFrom({ status: "nonsense", topic: "not-an-id", assignee: "x" })).toEqual({ status: "active", topicId: null, assignee: null, attention: false, cursor: null });
  });

  it("asks for unassigned cases, or all of them", () => {
    expect(listQuery(filtersFrom({ assignee: "none", status: "all" }), U1)).toEqual({ limit: 50, unassigned: true });
  });
});

const kase: Case = {
  id: "c1",
  number: 7,
  person: { id: "p1", first_name: "Avery", last_name: "Example", deleted: false },
  topic: { id: T1, name: "Housing" },
  summary: "Benefit letter",
  status: "open",
  assignee: null,
  due_on: "2026-12-20",
  agency: "Example Agency",
  agency_contact: null,
  agency_reference: null,
  consent_to_act: "verbal",
  consent_to_act_on: "2026-12-01",
  closed_at: null,
  last_activity_at: "",
  needs_attention: false,
  created_by: null,
  created_at: "",
  updated_at: "",
};

describe("bodies", () => {
  it("sends a new case without its empty fields", () => {
    expect(createBody("p1", { ...emptyCase, summary: " Passport ", agency: "Example Agency" })).toEqual({ person_id: "p1", summary: "Passport", agency: "Example Agency" });
  });

  it("sends only what changed, clearing what was emptied", () => {
    const before = caseToForm(kase);
    expect(updateBody({ ...before, status: "waiting", due_on: "", assignee_id: U1 }, before)).toEqual({ status: "waiting", assignee_id: U1, clear: ["due_on"] });
    expect(updateBody(before, before)).toEqual({});
  });

  it("sends consent to act with its day when it changes", () => {
    const before = caseToForm(kase);
    expect(updateBody({ ...before, consent_to_act: "written", consent_to_act_on: "2026-12-02" }, before)).toEqual({ consent_to_act: "written", consent_to_act_on: "2026-12-02" });
    expect(updateBody({ ...before, consent_to_act: "none", consent_to_act_on: "" }, before)).toEqual({ consent_to_act: "none" });
  });
});

describe("changeLines", () => {
  it("names topics and teammates, and leaves out merges and notes", () => {
    const lines = changeLines(
      { changes: { status: { from: "open", to: "closed" }, topic_id: { from: null, to: T1 }, assignee_id: { from: U1, to: null }, person_id: { from: "a", to: "b" } } },
      { topics: [{ id: T1, name: "Housing" }], team: [{ id: U1, name: "Sam" }] },
    );
    expect(lines).toEqual([
      { field: "status", from: "open", to: "closed" },
      { field: "topic_id", from: null, to: "Housing" },
      { field: "assignee_id", from: "Sam", to: null },
    ]);
  });
});
