import type { components } from "../api/schema.gen";

// A workspace's billing (decisions 0064 and 0065): comped, on a free
// trial until a time, or subscribed through Stripe: active, past due
// (a payment failed; a grace period until a time) or ended. When a trial
// or a subscription has ended, or the grace is up, the workspace is
// read-only: its team can still read and export, but the API refuses
// changes (workspace_read_only) and Writ sends no mailings, posts or
// automatic messages for it. The API says when; the app does not decide.

export type BillingStatus = components["schemas"]["BillingStatus"];

export type Billing = {
  status: BillingStatus;
  /** ISO time the trial ends; null unless on a trial. */
  trialEndsAt: string | null;
  /** ISO time a late payment makes the workspace read-only; null unless past due. */
  graceEndsAt: string | null;
  readOnly: boolean;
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
  if (!STATUSES.includes(b.status)) return { ...COMPED, readOnly: b.read_only === true };
  return { status: b.status, trialEndsAt: b.trial_ends_at ?? null, graceEndsAt: b.grace_ends_at ?? null, readOnly: b.read_only === true };
}

/** Whole days left in a trial at now, counting part of a day as one; 0 once it has ended. */
export function trialDaysLeft(trialEndsAt: string, now: Date): number {
  const left = new Date(trialEndsAt).getTime() - now.getTime();
  return left <= 0 ? 0 : Math.ceil(left / DAY);
}

/** Why a workspace is read-only: its trial ended, its subscription ended, or a payment is late past its grace. */
export type ReadOnlyReason = "trial" | "ended" | "pastDue";

/**
 * What the banner above every page says, if anything: that the workspace
 * is read-only (as the API says: the app does not decide it) and why,
 * that a payment failed and when the grace ends, or how many days its
 * trial has left once there are TRIAL_WARNING_DAYS or fewer.
 */
export type TrialBanner =
  | { kind: "readOnly"; reason: ReadOnlyReason }
  | { kind: "pastDue"; graceEndsAt: string }
  | { kind: "endsSoon"; days: number; endsAt: string };

export function trialBanner(b: Billing, now: Date): TrialBanner | null {
  if (b.readOnly) return { kind: "readOnly", reason: b.status === "ended" ? "ended" : b.status === "past_due" ? "pastDue" : "trial" };
  if (b.status === "past_due" && b.graceEndsAt) return { kind: "pastDue", graceEndsAt: b.graceEndsAt };
  if (b.status !== "trial" || !b.trialEndsAt) return null;
  const days = trialDaysLeft(b.trialEndsAt, now);
  return days > 0 && days <= TRIAL_WARNING_DAYS ? { kind: "endsSoon", days, endsAt: b.trialEndsAt } : null;
}

/**
 * The days left that Today shows, before the banner takes over: the whole
 * of a trial not yet in its last TRIAL_WARNING_DAYS. Null otherwise.
 */
export function trialDaysOnToday(b: Billing, now: Date): number | null {
  if (b.readOnly || b.status !== "trial" || !b.trialEndsAt) return null;
  const days = trialDaysLeft(b.trialEndsAt, now);
  return days > TRIAL_WARNING_DAYS ? days : null;
}
