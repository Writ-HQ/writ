import type { components } from "../api/schema.gen";
import type { Role } from "./roles";

// API keys (decision 0056): what the Settings page offers when making one.
// The API checks every rule again.

export type ApiKeyRole = components["schemas"]["ApiKeyRole"];
export type ApiKey = components["schemas"]["ApiKey"];

const order: readonly ApiKeyRole[] = ["admin", "staff", "volunteer"];
const rank: Record<Role, number> = { owner: 3, admin: 2, staff: 1, volunteer: 0 };

/** The roles a key made by this member may have: never more than their own, and never owner. */
export function keyRoles(maker: Role): ApiKeyRole[] {
  return order.filter((r) => rank[r] <= rank[maker]);
}

export function isKeyRole(value: unknown): value is ApiKeyRole {
  return (order as readonly unknown[]).includes(value);
}

/** How long a new key may last, in days; 0 is until it is revoked. The API allows two years at most. */
export const lifetimes = [0, 30, 90, 365] as const;
export type Lifetime = (typeof lifetimes)[number];

export function isLifetime(value: unknown): value is Lifetime {
  return (lifetimes as readonly unknown[]).includes(value);
}

/** When a key made now with this lifetime expires, or null for never. */
export function expiresAt(days: Lifetime, now: Date): string | null {
  return days === 0 ? null : new Date(now.getTime() + days * 86_400_000).toISOString();
}

export const MAX_KEY_NAME = 100;
