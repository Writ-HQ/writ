import { describe, expect, it } from "vitest";

import { change, knownTasks, taskHref, taskKinds } from "./today";

describe("knownTasks", () => {
  it("keeps the kinds it knows, in order, and skips the rest", () => {
    expect(
      knownTasks([
        { kind: "my_cases_overdue", count: 2 },
        { kind: "messages_to_answer", count: 4 },
        { kind: "unassigned_cases", count: 1 },
      ]),
    ).toEqual([
      { kind: "my_cases_overdue", count: 2 },
      { kind: "unassigned_cases", count: 1 },
    ]);
  });

  it("skips empty counts", () => {
    expect(knownTasks([{ kind: "my_cases_quiet", count: 0 }])).toEqual([]);
  });
});

describe("taskHref", () => {
  it("leads every kind to the cases list", () => {
    for (const k of taskKinds) expect(taskHref(k)).toMatch(/^\/app\/casework\?/);
  });

  it("filters to the caller's cases or to unassigned ones", () => {
    expect(taskHref("my_cases_overdue")).toContain("assignee=me");
    expect(taskHref("unassigned_cases")).toBe("/app/casework?assignee=none");
  });
});

describe("change", () => {
  it("is the fraction against the period before", () => {
    expect(change({ this_period: 6, last_period: 4 })).toBe(0.5);
    expect(change({ this_period: 2, last_period: 4 })).toBe(-0.5);
  });

  it("is null with nothing before", () => {
    expect(change({ this_period: 3, last_period: 0 })).toBeNull();
  });
});
