import type { components } from "../api/schema.gen";

// A workspace's billing (decision 0064): comped, or on a free trial until
// a time. When the trial has ended the workspace is read-only: its team
// can still read and export, but the API refuses changes
// (workspace_read_only) and Writ sends no mailings, posts or automatic
// messages for it.

export type BillingStatus = components["schemas"]["BillingStatus"];

export type Billing = {
  status: BillingStatus;
  /** ISO time the trial ends; null unless on a trial. */
  trialEndsAt: string | null;
  readOnly: boolean;
};

/** Comped: what an API older than billing means, as every workspace then was. */
export const COMPED: Billing = { status: "comped", trialEndsAt: null, readOnly: false };

/**
 * The days before a trial ends when the banner starts saying so on every
 * page: a choice of how the app shows it, the same week as the first
 * email (tenants.DueNotice), which decides nothing.
 */
export const TRIAL_WARNING_DAYS = 7;

const DAY = 24 * 60 * 60 * 1000;

/** A tenant's billing as the API sends it, or comped when it sends none. */
export function toBilling(b: components["schemas"]["TenantBilling"] | undefined): Billing {
  if (!b || (b.status !== "comped" && b.status !== "trial")) return COMPED;
  return { status: b.status, trialEndsAt: b.trial_ends_at ?? null, readOnly: b.read_only === true };
}

/** Whole days left in a trial at now, counting part of a day as one; 0 once it has ended. */
export function trialDaysLeft(trialEndsAt: string, now: Date): number {
  const left = new Date(trialEndsAt).getTime() - now.getTime();
  return left <= 0 ? 0 : Math.ceil(left / DAY);
}

/**
 * What the banner above every page says, if anything: that the workspace
 * is read-only (as the API says: the app does not decide it), or how many
 * days its trial has left once there are TRIAL_WARNING_DAYS or fewer.
 */
export type TrialBanner = { kind: "readOnly" } | { kind: "endsSoon"; days: number; endsAt: string };

export function trialBanner(b: Billing, now: Date): TrialBanner | null {
  if (b.readOnly) return { kind: "readOnly" };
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
