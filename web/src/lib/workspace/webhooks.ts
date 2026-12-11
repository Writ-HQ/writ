import type { components } from "../api/schema.gen";

// Webhooks (decision 0059): what the Settings pages offer. The API checks
// every rule again.

export type WebhookEventType = components["schemas"]["WebhookEventType"];
export type Webhook = components["schemas"]["Webhook"];
export type WebhookDelivery = components["schemas"]["WebhookDelivery"];

/** Every event an endpoint can choose, in the API's order. */
export const eventTypes: readonly WebhookEventType[] = [
  "person.created",
  "person.updated",
  "person.deleted",
  "person.restored",
  "person.merged",
  "consent.changed",
  "signup.confirmed",
  "case.opened",
  "case.updated",
  "case.closed",
  "membership.started",
  "membership.renewed",
  "membership.cancelled",
  "petition.signed",
];

/** The events a workspace can choose: membership events need the nonprofit pack (decision 0062), petition events the petitions pack (0068). */
export function eventTypesFor(packs: readonly string[]): readonly WebhookEventType[] {
  return eventTypes.filter(
    (e) => (!e.startsWith("membership.") || packs.includes("nonprofit")) && (!e.startsWith("petition.") || packs.includes("petitions")),
  );
}

export function isEventType(value: unknown): value is WebhookEventType {
  return (eventTypes as readonly unknown[]).includes(value);
}

/** Message keys cannot hold dots. */
export function eventKey(type: string): string {
  return type.replace(".", "__");
}

export const MAX_URL = 2000;
export const MAX_DESCRIPTION = 200;

/** Whether an address looks like one the API will take: https, a host, no user name or password. */
export function looksLikeEndpoint(value: string): boolean {
  try {
    const u = new URL(value.trim());
    return u.protocol === "https:" && u.hostname !== "" && u.username === "" && u.password === "" && value.length <= MAX_URL;
  } catch {
    return false;
  }
}
