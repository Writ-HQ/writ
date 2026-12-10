import { describe, expect, it } from "vitest";

import { canSubscribe, subscribed, type BillingAccount } from "./billing";

const account = (over: Partial<BillingAccount> = {}): BillingAccount => ({
  billing: { status: "trial", trial_ends_at: "2026-12-24T15:00:00Z", grace_ends_at: null, read_only: false },
  subscription: null,
  plans: ["monthly", "yearly"],
  customer: false,
  ...over,
});
const sub = (status: "pending" | "active" | "past_due" | "ended") => ({ status, plan: "monthly" as const, current_period_end: null, cancel_at_period_end: false });

describe("canSubscribe", () => {
  it("offers the plans on a trial", () => {
    expect(canSubscribe(account())).toBe(true);
  });

  it("offers nothing when this server takes no payments for Writ, or the workspace is comped", () => {
    expect(canSubscribe(account({ plans: [] }))).toBe(false);
    expect(canSubscribe(account({ billing: { status: "comped", trial_ends_at: null, grace_ends_at: null, read_only: false } }))).toBe(false);
  });

  it("offers nothing while a subscription is live, and again once it has ended", () => {
    expect(subscribed(account({ subscription: sub("active") }))).toBe(true);
    expect(canSubscribe(account({ subscription: sub("past_due") }))).toBe(false);
    expect(canSubscribe(account({ subscription: sub("ended") }))).toBe(true);
    expect(canSubscribe(account({ subscription: sub("pending") }))).toBe(true);
  });
});
