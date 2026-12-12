import { describe, expect, it } from "vitest";

import { billingState, COMPED, toBilling, trialBanner, trialDaysLeft, trialDaysOnToday, type Billing } from "./billing";

const now = new Date("2026-12-10T15:00:00Z");
const trial = (endsAt: string): Billing => ({ status: "trial", trialEndsAt: endsAt, graceEndsAt: null, readOnly: false });

describe("toBilling", () => {
  it("is comped when an older API sends no billing", () => {
    expect(toBilling(undefined)).toEqual(COMPED);
  });

  it("is comped for a status this app does not know", () => {
    expect(toBilling({ status: "paid" as never, trial_ends_at: null, grace_ends_at: null, read_only: false })).toEqual(COMPED);
  });

  it("takes a trial as the API sends it", () => {
    expect(toBilling({ status: "trial", trial_ends_at: "2026-12-24T15:00:00Z", grace_ends_at: null, read_only: false })).toEqual(
      trial("2026-12-24T15:00:00Z"),
    );
  });

  it("takes a late payment's grace, and read-only as the API says", () => {
    expect(toBilling({ status: "past_due", trial_ends_at: null, grace_ends_at: "2026-12-24T15:00:00Z", read_only: false })).toEqual({
      status: "past_due",
      trialEndsAt: null,
      graceEndsAt: "2026-12-24T15:00:00Z",
      readOnly: false,
    });
    expect(toBilling({ status: "paid" as never, trial_ends_at: null, grace_ends_at: null, read_only: true })).toEqual({ ...COMPED, readOnly: true });
  });
});

describe("trialDaysLeft", () => {
  it("counts part of a day as a day", () => {
    expect(trialDaysLeft("2026-12-17T15:00:00Z", now)).toBe(7);
    expect(trialDaysLeft("2026-12-17T15:00:01Z", now)).toBe(8);
    expect(trialDaysLeft("2026-12-10T15:00:01Z", now)).toBe(1);
  });

  it("is 0 once it has ended", () => {
    expect(trialDaysLeft("2026-12-10T15:00:00Z", now)).toBe(0);
    expect(trialDaysLeft("2026-11-01T00:00:00Z", now)).toBe(0);
  });
});

describe("a suspended workspace", () => {
  it("is read-only and says it is suspended, whatever it pays", () => {
    const at = "2026-12-12T10:00:00Z";
    const b = toBilling({ status: "active", trial_ends_at: null, grace_ends_at: null, read_only: true, suspended_at: at });
    expect(b).toMatchObject({ status: "active", readOnly: true, suspended: true });
    expect(trialBanner(b, new Date("2026-12-12T12:00:00Z"))).toEqual({ kind: "suspended" });
    expect(toBilling({ status: "comped", trial_ends_at: null, grace_ends_at: null, read_only: false, suspended_at: null }).suspended).toBeUndefined();
  });
});

describe("trialBanner", () => {
  it("says nothing for a comped workspace", () => {
    expect(trialBanner(COMPED, now)).toBeNull();
  });

  it("says nothing early in a trial", () => {
    expect(trialBanner(trial("2026-12-24T15:00:00Z"), now)).toBeNull();
  });

  it("counts down the last week", () => {
    expect(trialBanner(trial("2026-12-17T15:00:00Z"), now)).toEqual({ kind: "endsSoon", days: 7, endsAt: "2026-12-17T15:00:00Z" });
    expect(trialBanner(trial("2026-12-11T09:00:00Z"), now)).toEqual({ kind: "endsSoon", days: 1, endsAt: "2026-12-11T09:00:00Z" });
  });

  it("says read-only when the API does, and why", () => {
    expect(trialBanner({ ...trial("2026-12-09T15:00:00Z"), readOnly: true }, now)).toEqual({ kind: "readOnly", reason: "trial" });
    expect(trialBanner({ ...COMPED, status: "ended", readOnly: true }, now)).toEqual({ kind: "readOnly", reason: "ended" });
    expect(trialBanner({ ...COMPED, status: "past_due", graceEndsAt: "2026-12-09T15:00:00Z", readOnly: true }, now)).toEqual({
      kind: "readOnly",
      reason: "pastDue",
    });
  });

  it("says a payment failed during the grace", () => {
    expect(trialBanner({ ...COMPED, status: "past_due", graceEndsAt: "2026-12-20T15:00:00Z" }, now)).toEqual({
      kind: "pastDue",
      graceEndsAt: "2026-12-20T15:00:00Z",
    });
  });

  it("says nothing for a paid workspace", () => {
    expect(trialBanner({ ...COMPED, status: "active" }, now)).toBeNull();
  });

  it("decides nothing itself once the end has passed", () => {
    expect(trialBanner(trial("2026-12-10T14:00:00Z"), now)).toBeNull();
  });
});

describe("billingState", () => {
  it("reads each status with its time", () => {
    expect(billingState(COMPED, now)).toEqual({ kind: "comped" });
    expect(billingState(trial("2026-12-24T15:00:00Z"), now)).toEqual({ kind: "trial", endsAt: "2026-12-24T15:00:00Z", days: 14 });
    expect(billingState({ ...COMPED, status: "active" }, now)).toEqual({ kind: "active" });
    expect(billingState({ ...COMPED, status: "past_due", graceEndsAt: "2026-12-20T15:00:00Z" }, now)).toEqual({
      kind: "pastDue",
      graceEndsAt: "2026-12-20T15:00:00Z",
    });
    expect(billingState({ ...COMPED, status: "ended", readOnly: true }, now)).toEqual({ kind: "ended" });
  });

  it("is read-only as the API says", () => {
    expect(billingState({ ...trial("2026-12-09T15:00:00Z"), readOnly: true }, now)).toEqual({ kind: "trialEnded", endedAt: "2026-12-09T15:00:00Z" });
    expect(billingState({ ...COMPED, status: "past_due", graceEndsAt: "2026-12-09T15:00:00Z", readOnly: true }, now)).toEqual({
      kind: "pastDueReadOnly",
    });
  });
});

describe("trialDaysOnToday", () => {
  it("shows the days left until the banner takes over", () => {
    expect(trialDaysOnToday(trial("2026-12-24T15:00:00Z"), now)).toBe(14);
    expect(trialDaysOnToday(trial("2026-12-17T15:00:01Z"), now)).toBe(8);
    expect(trialDaysOnToday(trial("2026-12-17T15:00:00Z"), now)).toBeNull();
  });

  it("shows nothing when comped or read-only", () => {
    expect(trialDaysOnToday(COMPED, now)).toBeNull();
    expect(trialDaysOnToday({ ...trial("2026-12-24T15:00:00Z"), readOnly: true }, now)).toBeNull();
  });
});
