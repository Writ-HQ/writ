import { describe, expect, it } from "vitest";

import type { components } from "../api/schema.gen";
import { listsFor, listsNotFor, nextAssignees, sameMembers, toAssignable, volunteersOf } from "./volunteers";

type Member = components["schemas"]["Member"];

const ana = "00000000-0000-4000-8000-00000000000a";
const ben = "00000000-0000-4000-8000-00000000000b";
const cy = "00000000-0000-4000-8000-00000000000c";
const gone = "00000000-0000-4000-8000-0000000000ff";

const member = (user_id: string, role: Member["role"], display_name = ""): Member => ({
  id: `m-${user_id}`,
  user_id,
  display_name,
  email: null,
  role,
  created_at: "2026-11-01T12:00:00Z",
  updated_at: "2026-11-01T12:00:00Z",
});

describe("volunteersOf", () => {
  it("keeps only volunteers, in the team's order", () => {
    const got = volunteersOf([member(ana, "staff"), member(ben, "volunteer", "Ben Tremblay"), member(cy, "volunteer"), member(gone, "owner")]);
    expect(got.map((v) => v.user_id)).toEqual([ben, cy]);
    expect(got[0]).toEqual({ id: `m-${ben}`, user_id: ben, display_name: "Ben Tremblay", email: null, created_at: "2026-11-01T12:00:00Z" });
  });
});

describe("lists per volunteer", () => {
  const lists = [
    toAssignable({ id: "l1", name: "Lakeview doors", assignees: [{ id: ana, display_name: "Ana" }, { id: ben, display_name: "Ben" }] }),
    toAssignable({ id: "l2", name: "French speakers", assignees: [] }),
    toAssignable({ id: "l3", name: "Phone tree", assignees: [{ id: ben, display_name: "Ben" }] }),
  ];

  it("finds the lists assigned to someone", () => {
    expect(listsFor(ben, lists).map((l) => l.id)).toEqual(["l1", "l3"]);
    expect(listsFor(cy, lists)).toEqual([]);
  });

  it("offers the others", () => {
    expect(listsNotFor(ben, lists).map((l) => l.id)).toEqual(["l2"]);
    expect(listsNotFor(cy, lists).map((l) => l.id)).toEqual(["l1", "l2", "l3"]);
  });
});

describe("nextAssignees", () => {
  const active = [ana, ben, cy];

  it("adds one volunteer and keeps everyone already assigned", () => {
    expect(nextAssignees([ana, ben], active, cy, true)).toEqual([ana, ben, cy]);
  });

  it("removes one volunteer and keeps everyone else", () => {
    expect(nextAssignees([ana, ben, cy], active, ben, false)).toEqual([ana, cy]);
  });

  it("assigns to an empty list", () => {
    expect(nextAssignees([], active, ana, true)).toEqual([ana]);
  });

  it("removes the last assignee, leaving the list assigned to no one", () => {
    expect(nextAssignees([ana], active, ana, false)).toEqual([]);
  });

  it("does not repeat someone already assigned", () => {
    expect(nextAssignees([ana, ben], active, ben, true)).toEqual([ana, ben]);
  });

  it("leaves the set alone when removing someone not assigned", () => {
    expect(nextAssignees([ana, ben], active, cy, false)).toEqual([ana, ben]);
  });

  it("drops people no longer on the team, which the API would refuse", () => {
    expect(nextAssignees([gone, ana], active, cy, true)).toEqual([ana, cy]);
    expect(nextAssignees([ana, gone, ben], active, ben, false)).toEqual([ana]);
  });

  it("drops repeats in what it was given", () => {
    expect(nextAssignees([ana, ana, ben], active, cy, true)).toEqual([ana, ben, cy]);
  });
});

describe("sameMembers", () => {
  it("ignores order", () => {
    expect(sameMembers([ana, ben], [ben, ana])).toBe(true);
    expect(sameMembers([ana], [ana, ben])).toBe(false);
    expect(sameMembers([], [])).toBe(true);
  });
});
