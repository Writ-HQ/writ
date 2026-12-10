import type { components } from "../api/schema.gen";

// The workspace's subscription to Writ (decision 0065), as the API gives
// it to owners.

export type BillingAccount = components["schemas"]["BillingAccount"];
export type BillingPlan = components["schemas"]["BillingPlan"];

/** Whether the workspace pays for, or owes for, a subscription now: a second is not started while one is. */
export function subscribed(a: BillingAccount): boolean {
  return a.subscription?.status === "active" || a.subscription?.status === "past_due";
}

/** Whether an owner can start a subscription here: plans on offer, not comped, none live. */
export function canSubscribe(a: BillingAccount): boolean {
  return a.plans.length > 0 && a.billing.status !== "comped" && !subscribed(a);
}
