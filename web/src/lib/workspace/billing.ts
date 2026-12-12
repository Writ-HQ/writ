import type { components } from "../api/schema.gen";

// A workspace's billing (decisions 0064 and 0065): comped, on a free
// trial until a time, or subscribed through Stripe: active, past due
// (a payment failed; a grace period until a time) or ended. When a trial
// or a subscription has ended, or the grace is up, the workspace is
// read-only: its team can still read and export, but the API refuses
// changes (workspace_read_only) and Writ sends no mailings, posts or
// automatic messages for it. The API says when; the app does not decide.
// A workspace Writ has suspended (decision 0076) is read-only too,
// whatever it pays, and the API refuses changes with workspace_suspended.

export type BillingStatus = components["schemas"]["BillingStatus"];

export type Billing = {
  status: BillingStatus;
  /** ISO time the trial ends; null unless on a trial. */
  trialEndsAt: string | null;
  /** ISO time a late payment makes the workspace read-only; null unless past due. */
  graceEndsAt: string | null;
  readOnly: boolean;
  /** Writ has suspended the workspace (decision 0076); absent means not. */
  suspended?: boolean;
};

const STATUSES: readonly BillingStatus[] = ["comped", "trial", "active", "past_due", "ended"];

/** Comped: what an API older than billing means, as every workspace then was. */
export const COMPED: Billing = { status: "comped", trialEndsAt: null, graceEndsAt: null, readOnly: false };

/**
 * The days before a trial ends when the banner starts saying so on every
 * page: a choice of how the app shows it, the same week as the first
 * email (tenants.DueNotice), which decides nothing.
 */
export const TRIAL_WARNING_DAYS = 7;

const DAY = 24 * 60 * 60 * 1000;

/**
 * A tenant's billing as the API sends it, or comped when it sends none.
 * A status this app does not know is shown as comped, read-only if the API
 * says so.
 */
export function toBilling(b: components["schemas"]["TenantBilling"] | undefined): Billing {
  if (!b) return COMPED;
  const suspended = b.suspended_at != null ? { suspended: true } : {};
  if (!STATUSES.includes(b.status)) return { ...COMPED, readOnly: b.read_only === true, ...suspended };
  return { status: b.status, trialEndsAt: b.trial_ends_at ?? null, graceEndsAt: b.grace_ends_at ?? null, readOnly: b.read_only === true, ...suspended };
}

/** Whole days left in a trial at now, counting part of a day as one; 0 once it has ended. */
export function trialDaysLeft(trialEndsAt: string, now: Date): number {
  const left = new Date(trialEndsAt).getTime() - now.getTime();
  return left <= 0 ? 0 : Math.ceil(left / DAY);
}

/**
 * Where a workspace stands, as every view words it: the one place the
 * status, its times and read-only (as the API says it) are read together.
 * A trial or late payment is read-only once the API says so; `ended` is
 * always read-only.
 */
export type BillingState =
  | { kind: "comped" }
  | { kind: "trial"; endsAt: string; days: number }
  | { kind: "trialEnded"; endedAt: string | null }
  | { kind: "active" }
  | { kind: "pastDue"; graceEndsAt: string }
  | { kind: "pastDueReadOnly" }
  | { kind: "ended" };

export function billingState(b: Billing, now: Date): BillingState {
  switch (b.status) {
    case "trial":
      return b.readOnly || !b.trialEndsAt ? { kind: "trialEnded", endedAt: b.trialEndsAt } : { kind: "trial", endsAt: b.trialEndsAt, days: trialDaysLeft(b.trialEndsAt, now) };
    case "past_due":
      return b.readOnly || !b.graceEndsAt ? { kind: "pastDueReadOnly" } : { kind: "pastDue", graceEndsAt: b.graceEndsAt };
    case "active":
    case "ended":
      return { kind: b.status };
    default:
      return { kind: "comped" };
  }
}

/** Why a workspace is read-only: its trial ended, its subscription ended, or a payment is late past its grace. */
export type ReadOnlyReason = "trial" | "ended" | "pastDue";

/**
 * What the banner above every page says, if anything: that Writ has
 * suspended the workspace, that it is read-only (as the API says: the app does not decide it) and why,
 * that a payment failed and when the grace ends, or how many days its
 * trial has left once there are TRIAL_WARNING_DAYS or fewer.
 */
export type TrialBanner =
  | { kind: "suspended" }
  | { kind: "readOnly"; reason: ReadOnlyReason }
  | { kind: "pastDue"; graceEndsAt: string }
  | { kind: "endsSoon"; days: number; endsAt: string };

export function trialBanner(b: Billing, now: Date): TrialBanner | null {
  // Suspended comes first: paying would not change it.
  if (b.suspended) return { kind: "suspended" };
  const state = billingState(b, now);
  switch (state.kind) {
    case "trialEnded":
      return { kind: "readOnly", reason: "trial" };
    case "pastDueReadOnly":
      return { kind: "readOnly", reason: "pastDue" };
    case "ended":
      return { kind: "readOnly", reason: "ended" };
    case "pastDue":
      return state;
    case "trial":
      return state.days > 0 && state.days <= TRIAL_WARNING_DAYS ? { kind: "endsSoon", days: state.days, endsAt: state.endsAt } : null;
    default:
      // A status this app does not know is comped here, read-only if the API says so.
      return b.readOnly ? { kind: "readOnly", reason: "trial" } : null;
  }
}

/**
 * The days left that Today shows, before the banner takes over: the whole
 * of a trial not yet in its last TRIAL_WARNING_DAYS. Null otherwise.
 */
export function trialDaysOnToday(b: Billing, now: Date): number | null {
  const state = billingState(b, now);
  return state.kind === "trial" && state.days > TRIAL_WARNING_DAYS ? state.days : null;
}
