import type { components } from "../api/schema.gen";

// The workspace's subscription to Writ (decision 0065), as the API gives
// it to owners. Whether an owner can subscribe is the API's to say
// (can_subscribe); the app only shows it.

export type BillingAccount = components["schemas"]["BillingAccount"];
export type BillingPlan = components["schemas"]["BillingPlan"];
