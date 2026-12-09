import { describe, expect, it } from "vitest";

import { createBody, dueState, filtersFrom, formValues, listQuery, titleOk, updateBody, type Task } from "./tasks";

const task = (over: Partial<Task> = {}): Task => ({
  id: "0190c1b4-0000-7000-8000-000000000001",
  title: "Call back",
  notes: "",
  person: null,
  assignee: { id: "u1", display_name: "Sam Example" },
  due_on: "2030-06-15",
  overdue: false,
  done: false,
  done_at: null,
  done_by: null,
  created_by: null,
  created_at: "2030-06-01T12:00:00Z",
  updated_at: "2030-06-01T12:00:00Z",
  ...over,
});

describe("filtersFrom", () => {
  it("is the caller's open tasks by default", () => {
    expect(filtersFrom({})).toEqual({ view: "mine", due: null, cursor: null });
  });

  it("keeps what it knows and drops the rest", () => {
    expect(filtersFrom({ view: "all", due: "overdue", after: "abc" })).toEqual({ view: "all", due: "overdue", cursor: "abc" });
    expect(filtersFrom({ view: "everything", due: "soon" })).toEqual({ view: "mine", due: null, cursor: null });
  });

  it("never filters done tasks by their due day", () => {
    expect(filtersFrom({ view: "done", due: "today" }).due).toBeNull();
  });
});

describe("listQuery", () => {
  it("asks for each view", () => {
    expect(listQuery({ view: "mine", due: "today", cursor: null })).toEqual({ limit: 50, mine: true, due: "today" });
    expect(listQuery({ view: "all", due: null, cursor: "c" })).toEqual({ limit: 50, cursor: "c" });
    expect(listQuery({ view: "unassigned", due: null, cursor: null })).toEqual({ limit: 50, unassigned: true });
    expect(listQuery({ view: "done", due: null, cursor: null })).toEqual({ limit: 50, status: "done" });
  });
});

describe("dueState", () => {
  const today = "2030-06-15";
  it("compares with today on the workspace's clock", () => {
    expect(dueState(task({ due_on: "2030-06-14" }), today)).toBe("overdue");
    expect(dueState(task({ due_on: today }), today)).toBe("today");
    expect(dueState(task({ due_on: "2030-06-16" }), today)).toBe("later");
    expect(dueState(task({ due_on: null }), today)).toBe("none");
    expect(dueState(task({ due_on: "2030-06-14", done: true }), today)).toBe("done");
  });
});

describe("bodies", () => {
  it("leaves empty values out when adding", () => {
    expect(createBody({ title: " Call back ", notes: " ", assignee_id: "", due_on: "", person_id: "p1" })).toEqual({ title: "Call back", person_id: "p1" });
  });

  it("sends only what changed, and clears what was emptied", () => {
    const before = task({ person: { id: "p1", first_name: "Alex", last_name: "", deleted: false } });
    expect(updateBody(before, formValues(before))).toEqual({});
    expect(updateBody(before, { ...formValues(before), title: "Called", due_on: "", assignee_id: "u2" })).toEqual({
      title: "Called",
      assignee_id: "u2",
      clear: ["due_on"],
    });
    expect(updateBody(before, { ...formValues(before), person_id: "", assignee_id: "" }).clear).toEqual(["assignee_id", "person_id"]);
  });
});

describe("titleOk", () => {
  it("takes one line that is not empty", () => {
    expect(titleOk("Call back")).toBe(true);
    expect(titleOk("  ")).toBe(false);
    expect(titleOk("two\nlines")).toBe(false);
    expect(titleOk("a".repeat(201))).toBe(false);
  });
});
