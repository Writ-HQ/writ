import { describe, expect, it } from "vitest";

import { byDay, itemHref, mailingOutcome, timelineQuery, visibleSources, type TimelineItem } from "./activities";

const item = (at: string, extra: Partial<TimelineItem> = {}): TimelineItem => ({ id: at, kind: "activity", at, by: null, ...extra });
const mail = { id: "m1", name: "Spring", delivered: false, bounced: false, complained: false, clicked: false, unsubscribed: false };

describe("the timeline", () => {
  it("shows each role what the API shows it", () => {
    expect(visibleSources("staff", [])).toEqual(["activities", "cases", "mailings", "consent", "conversations"]);
    expect(visibleSources("volunteer", ["nonprofit"])).toEqual([]);
  });

  it("shows memberships only in a workspace with the nonprofit pack", () => {
    expect(visibleSources("staff", ["nonprofit", "payments"])).toContain("memberships");
    expect(visibleSources("owner", ["political"])).not.toContain("memberships");
  });

  it("links cases, mailings, conversations and memberships", () => {
    expect(itemHref(item("2026-12-01T10:00:00Z", { kind: "case_opened", case: { id: "c1", number: 4, summary: "x" } }))).toBe("/app/casework/c1");
    expect(itemHref(item("2026-12-01T10:00:00Z", { kind: "mailing_sent", mailing: mail }))).toBe("/app/email/m1");
    expect(itemHref(item("2026-12-01T10:00:00Z", { kind: "conversation", conversation: { id: "t1", platform: "facebook", account_name: "Page", status: "open" } }))).toBe(
      "/app/inbox/t1",
    );
    const membership = { id: "ms1", type_id: "y1", name_en: "Annual", name_fr: null, starts_on: null, ends_on: null, paid_by: null };
    expect(itemHref(item("2026-12-01T10:00:00Z", { kind: "membership_cancelled", membership }))).toBe("/app/memberships/ms1");
    expect(itemHref(item("2026-12-01T10:00:00Z"))).toBeNull();
  });

  it("says the worst a mailing came to", () => {
    expect(mailingOutcome(mail)).toBe("sent");
    expect(mailingOutcome({ ...mail, delivered: true, clicked: true })).toBe("clicked");
    expect(mailingOutcome({ ...mail, delivered: true, unsubscribed: true, clicked: true })).toBe("unsubscribed");
    expect(mailingOutcome({ ...mail, bounced: true })).toBe("bounced");
    expect(mailingOutcome({ ...mail, delivered: true, complained: true })).toBe("complained");
  });

  it("groups by the day on the workspace's clock", () => {
    // 02:00 UTC on the 2nd is still the 1st in Vancouver.
    const groups = byDay([item("2026-12-02T18:00:00Z"), item("2026-12-02T02:00:00Z"), item("2026-12-01T20:00:00Z")], "America/Vancouver");
    expect(groups.map((g) => [g.day, g.items.length])).toEqual([
      ["2026-12-02", 1],
      ["2026-12-01", 2],
    ]);
  });

  it("asks for only some kinds when only some are chosen", () => {
    const all = visibleSources("staff", []);
    expect(timelineQuery([], all, null)).toEqual({ limit: 25 });
    expect(timelineQuery(all, all, "c")).toEqual({ limit: 25, cursor: "c" });
    expect(timelineQuery(["cases"], all, null)).toEqual({ limit: 25, show: ["cases"] });
  });
});
