import type { components } from "../api/schema.gen";

// The workspace's subscription to Writ (decisions 0065 and 0087), as the
// API gives it to owners. Whether an owner can subscribe is the API's to say
// (can_subscribe); the app only shows it.

export type BillingAccount = components["schemas"]["BillingAccount"];
export type BillingPlan = components["schemas"]["BillingPlan"];
export type BillingCheckout = components["schemas"]["BillingCheckout"];
