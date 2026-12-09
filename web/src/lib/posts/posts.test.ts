import { describe, expect, it } from "vitest";

import {
  approveBlocker,
  canApprove,
  canDelete,
  canEdit,
  canReject,
  canSubmit,
  checkForm,
  createBody,
  emptyPost,
  filtersFrom,
  isLink,
  listQuery,
  postableAccounts,
  postToForm,
  stateOf,
  updateBody,
  type Post,
  type SocialAccount,
} from "./posts";

const PAGE = "11111111-1111-4111-8111-111111111111";
const PAGE2 = "33333333-3333-4333-8333-333333333333";
const now = new Date("2026-12-03T15:00:00Z");

const post = (over: Partial<Post> = {}): Post => ({
  id: "p1",
  account_id: PAGE,
  platform: "facebook",
  text: "Our office is open until 4 p.m. on Friday.",
  link: null,
  scheduled_for: null,
  status: "draft",
  failure: null,
  review_note: null,
  sent_back_by: null,
  sent_back_at: null,
  created_by: { id: "u1", display_name: "Sam Example" },
  submitted_by: null,
  submitted_at: null,
  approved_by: null,
  approved_at: null,
  external_id: null,
  published_at: null,
  created_at: "2026-12-01T15:00:00Z",
  updated_at: "2026-12-01T15:00:00Z",
  pictures: [],
  ...over,
});

const account = (over: Partial<SocialAccount> = {}): SocialAccount => ({
  id: PAGE,
  platform: "facebook",
  external_id: "100",
  name: "Example Community Office",
  status: "connected",
  connected_by: "u1",
  connected_at: "",
  disconnected_at: null,
  needs_reconnect_since: null,
  history_import: null,
  history_imported_at: null,
  history_conversations: 0,
  history_messages: 0,
  created_at: "",
  updated_at: "",
  ...over,
});

describe("states", () => {
  it("calls a draft with a note sent back", () => {
    expect(stateOf(post())).toBe("draft");
    expect(stateOf(post({ review_note: "Add the room number." }))).toBe("sent_back");
    expect(stateOf(post({ status: "pending", review_note: null }))).toBe("pending");
  });

  it("allows each step only from where the API does", () => {
    const at = (status: Post["status"]) => post({ status });
    expect(["draft", "pending", "scheduled", "failed"].every((s) => canEdit(at(s as Post["status"])))).toBe(true);
    expect(canEdit(at("publishing")) || canEdit(at("published"))).toBe(false);
    expect(canDelete(at("published"))).toBe(true);
    expect(canDelete(at("publishing"))).toBe(false);
    expect(canSubmit(at("draft")) && !canSubmit(at("pending"))).toBe(true);
    expect(canApprove(at("draft")) && canApprove(at("pending")) && !canApprove(at("scheduled"))).toBe(true);
    expect(canReject(at("pending")) && !canReject(at("draft"))).toBe(true);
  });

  it("says before approving why the API would refuse", () => {
    expect(approveBlocker(post(), account(), now)).toBeNull();
    expect(approveBlocker(post({ scheduled_for: "2026-12-04T15:00:00Z" }), account(), now)).toBeNull();
    expect(approveBlocker(post({ scheduled_for: "2026-12-03T14:00:00Z" }), account(), now)).toBe("past");
    expect(approveBlocker(post(), account({ status: "disconnected" }), now)).toBe("disconnected");
    expect(approveBlocker(post(), undefined, now)).toBe("disconnected");
  });
});

describe("the list", () => {
  it("reads known filters and ignores the rest", () => {
    expect(filtersFrom({})).toEqual({ status: "all", cursor: null });
    expect(filtersFrom({ status: "pending", after: "c2" })).toEqual({ status: "pending", cursor: "c2" });
    expect(filtersFrom({ status: "rejected", after: "x".repeat(501) })).toEqual({ status: "all", cursor: null });
    expect(listQuery(filtersFrom({}))).toEqual({ limit: 50 });
    expect(listQuery(filtersFrom({ status: "scheduled", after: "c2" }))).toEqual({ limit: 50, cursor: "c2", status: "scheduled", order: "scheduled" });
    expect(listQuery(filtersFrom({ status: "pending" }))).toEqual({ limit: 50, status: "pending", order: "scheduled" });
    expect(listQuery(filtersFrom({ status: "published" }))).toEqual({ limit: 50, status: "published" });
  });


  it("offers connected Facebook Pages and Instagram accounts", () => {
    const list = [
      account(),
      account({ id: PAGE2, status: "disconnected" }),
      account({ id: "ig", platform: "instagram" }),
      account({ id: "ig2", platform: "instagram", status: "disconnected" }),
    ];
    expect(postableAccounts(list).map((a) => a.id)).toEqual([PAGE, "ig"]);
  });
});

describe("the form", () => {
  it("checks links as the API does", () => {
    expect(isLink("https://example.ca/town-hall")).toBe(true);
    expect(isLink("http://example.ca")).toBe(true);
    expect(isLink("ftp://example.ca")).toBe(false);
    expect(isLink("example.ca")).toBe(false);
    expect(isLink("https://example.ca/a b")).toBe(false);
    expect(isLink(`https://example.ca/${"a".repeat(2000)}`)).toBe(false);
  });

  it("finds what needs fixing", () => {
    expect(checkForm({ ...emptyPost(PAGE), text: "Town hall on Tuesday." }, now)).toEqual({});
    expect(checkForm(emptyPost(""), now)).toEqual({ account_id: "required", text: "required" });
    expect(checkForm({ ...emptyPost(PAGE), text: "x".repeat(5001) }, now)).toEqual({ text: "tooLong" });
    expect(checkForm({ ...emptyPost(PAGE), text: "Hi", link: "example.ca" }, now)).toEqual({ link: "link" });
  });

  it("checks the time to publish, in Eastern time", () => {
    const base = { ...emptyPost(PAGE), text: "Hi", when: "at" as const };
    expect(checkForm({ ...base, date: "", time: "" }, now)).toEqual({ date: "noTime" });
    expect(checkForm({ ...base, date: "2026-12-04", time: "" }, now)).toEqual({ time: "noTime" });
    // 10 a.m. Eastern is 15:00 UTC: now, so not ahead.
    expect(checkForm({ ...base, date: "2026-12-03", time: "10:00" }, now)).toEqual({ time: "past" });
    expect(checkForm({ ...base, date: "2026-12-03", time: "10:05" }, now)).toEqual({});
    expect(checkForm({ ...base, date: "2027-03-14", time: "02:15" }, now)).toEqual({ time: "noSuchTime" });
  });

  it("sends a new post without its empty fields, its time in UTC", () => {
    expect(createBody({ ...emptyPost(PAGE), text: "Office hours this week", link: " https://example.ca " })).toEqual({
      account_id: PAGE,
      text: "Office hours this week",
      link: "https://example.ca",
    });
    expect(createBody({ ...emptyPost(PAGE), text: "Town hall", when: "at", date: "2027-03-15", time: "18:30" })).toEqual({
      account_id: PAGE,
      text: "Town hall",
      scheduled_for: "2027-03-15T22:30:00Z",
    });
    // A time typed and then "as soon as approved" chosen is not sent.
    expect(createBody({ ...emptyPost(PAGE), text: "Hi", when: "approved", date: "2027-01-01", time: "09:00" })).toEqual({ account_id: PAGE, text: "Hi" });
  });

  it("reads a post back into the form on Eastern time", () => {
    expect(postToForm(post({ scheduled_for: "2026-11-01T06:30:00Z", link: "https://example.ca" }))).toEqual({
      account_id: PAGE,
      text: post().text,
      link: "https://example.ca",
      when: "at",
      date: "2026-11-01",
      time: "01:30",
      pictures: [],
    });
    expect(postToForm(post()).when).toBe("approved");
    expect(postToForm(post({ pictures: [{ media_id: "m1", alt_text: null, width: 1080, height: 1350 }] })).pictures).toEqual([
      { media_id: "m1", alt_text: "", width: 1080, height: 1350 },
    ]);
  });

  it("sends only what changed, clearing what was emptied", () => {
    const before = postToForm(post({ link: "https://example.ca", scheduled_for: "2026-12-10T15:00:00Z" }));
    expect(updateBody(before, before)).toEqual({});
    expect(updateBody({ ...before, link: "", when: "approved" }, before)).toEqual({ clear: ["link", "scheduled_for"] });
    expect(updateBody({ ...before, time: "11:00", account_id: PAGE2 }, before)).toEqual({ account_id: PAGE2, scheduled_for: "2026-12-10T16:00:00Z" });
    const unscheduled = postToForm(post());
    expect(updateBody({ ...unscheduled, text: "New words", when: "at", date: "2026-12-10", time: "09:00" }, unscheduled)).toEqual({
      text: "New words",
      scheduled_for: "2026-12-10T14:00:00Z",
    });
  });

  it("sends pictures in order with their descriptions, and only when they changed", () => {
    const a = { media_id: "m1", alt_text: " The front door ", width: 100, height: 100 };
    const b = { media_id: "m2", alt_text: "", width: 100, height: 100 };
    expect(createBody({ ...emptyPost(PAGE), text: "Hi", pictures: [a, b] })).toEqual({
      account_id: PAGE,
      text: "Hi",
      pictures: [{ media_id: "m1", alt_text: "The front door" }, { media_id: "m2" }],
    });
    expect(createBody({ ...emptyPost(PAGE), text: "Hi" })).toEqual({ account_id: PAGE, text: "Hi" });
    const before = { ...postToForm(post()), pictures: [a, b] };
    expect(updateBody({ ...before, pictures: [{ ...a, alt_text: "The front door" }, b] }, before)).toEqual({});
    expect(updateBody({ ...before, pictures: [b, a] }, before)).toEqual({ pictures: [{ media_id: "m2" }, { media_id: "m1", alt_text: "The front door" }] });
    expect(updateBody({ ...before, pictures: [] }, before)).toEqual({ pictures: [] });
  });

  it("checks Instagram's rules only for Instagram", () => {
    const now = new Date("2026-12-03T15:00:00Z");
    const square = { media_id: "m1", alt_text: "", width: 1080, height: 1080 };
    const wide = { ...square, media_id: "m2", width: 2000, height: 1000 };
    const v = { ...emptyPost(PAGE), text: "Town hall on Tuesday." };
    expect(checkForm(v, now, undefined, "facebook")).toEqual({});
    expect(checkForm(v, now, undefined, "instagram")).toEqual({ pictures: "noPicture" });
    expect(checkForm({ ...v, pictures: [square] }, now, undefined, "instagram")).toEqual({});
    expect(checkForm({ ...v, pictures: [square, wide] }, now, undefined, "instagram")).toEqual({ pictures: "ratio" });
    expect(checkForm({ ...v, pictures: [wide] }, now, undefined, "facebook")).toEqual({});
    expect(checkForm({ ...v, text: "a".repeat(2201), pictures: [square] }, now, undefined, "instagram")).toEqual({ text: "caption" });
    expect(checkForm({ ...v, pictures: [{ ...square, alt_text: "a".repeat(1001) }] }, now, undefined, "facebook")).toEqual({ pictures: "altTooLong" });
  });
});
