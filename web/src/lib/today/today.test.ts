import { describe, expect, it } from "vitest";

import { change, checklistHref, checklistItems, knownChecklist, knownTasks, taskHref, taskKinds, upcomingPosts } from "./today";

describe("knownChecklist", () => {
  it("keeps the items it knows, in order, and skips the rest", () => {
    expect(
      knownChecklist([
        { item: "add_people", done: true },
        { item: "take_a_donation", done: false },
        { item: "send_mailing", done: false },
      ]),
    ).toEqual([
      { item: "add_people", done: true },
      { item: "send_mailing", done: false },
    ]);
  });

  it("is null when there is none, or nothing it knows is left to do", () => {
    expect(knownChecklist(null)).toBeNull();
    expect(knownChecklist(undefined)).toBeNull();
    expect(knownChecklist([])).toBeNull();
    expect(knownChecklist([{ item: "add_people", done: true }, { item: "take_a_donation", done: false }])).toBeNull();
  });
});

describe("checklistHref", () => {
  it("leads every item into the app, each somewhere of its own", () => {
    const hrefs = checklistItems.map(checklistHref);
    for (const h of hrefs) expect(h).toMatch(/^\/app\//);
    expect(new Set(hrefs).size).toBe(checklistItems.length);
  });
});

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
  it("leads every kind to the cases, tasks or memberships list", () => {
    for (const k of taskKinds) expect(taskHref(k)).toMatch(/^\/app\/(casework|tasks|memberships)\?/);
  });

  it("leads memberships to those ending or lapsed", () => {
    expect(taskHref("memberships_ending")).toBe("/app/memberships?status=ending");
    expect(taskHref("memberships_lapsed")).toBe("/app/memberships?status=lapsed");
  });

  it("leads the caller's tasks to their open tasks, by when they are due", () => {
    expect(taskHref("my_tasks_overdue")).toBe("/app/tasks?due=overdue");
    expect(taskHref("my_tasks_due_today")).toBe("/app/tasks?due=today");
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

describe("upcomingPosts", () => {
  const post = (id: string, status = "scheduled") => ({ id, text: `Post ${id}`, scheduled_for: "2026-12-10T14:00:00Z", account_id: "a1", platform: "facebook" as const, status });

  it("names each post's account", () => {
    expect(upcomingPosts([post("p1")], [{ id: "a1", name: "Riverside office" }])).toEqual([
      { id: "p1", text: "Post p1", at: "2026-12-10T14:00:00Z", account: "Riverside office", platform: "facebook" },
    ]);
  });

  it("keeps only scheduled posts, and at most three, in the API's order", () => {
    const got = upcomingPosts([post("p1"), post("p2", "draft"), post("p3"), post("p4"), post("p5")], []);
    expect(got.map((p) => p.id)).toEqual(["p1", "p3", "p4"]);
  });

  it("leaves the account empty when it is unknown", () => {
    expect(upcomingPosts([post("p1")], [])[0]?.account).toBe("");
  });
});
