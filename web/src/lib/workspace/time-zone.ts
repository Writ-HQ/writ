import type { components } from "../api/schema.gen";

// A workspace's clock (the tenant's time_zone, decision 0030): what
// "today" and "late" mean, and the zone the app shows and takes times in.

export type TimeZone = components["schemas"]["TimeZone"];

/**
 * Canada's zones, west to east, as the API takes them. Each place on
 * standard time all year (Creston, Atikokan, Blanc-Sablon) follows the zone
 * whose standard time it keeps. time-zone.test.ts checks this is the API's
 * list.
 */
export const timeZones = [
  "America/Vancouver",
  "America/Whitehorse",
  "America/Edmonton",
  "America/Creston",
  "America/Regina",
  "America/Winnipeg",
  "America/Toronto",
  "America/Atikokan",
  "America/Halifax",
  "America/Blanc-Sablon",
  "America/St_Johns",
] as const satisfies readonly TimeZone[];

/** A workspace's zone until an owner or admin changes it. */
export const DEFAULT_TIME_ZONE: TimeZone = "America/Toronto";

export function isTimeZone(value: unknown): value is TimeZone {
  return typeof value === "string" && (timeZones as readonly string[]).includes(value);
}

/** The date (YYYY-MM-DD) on `zone`'s clock at `now`. */
export function todayIn(zone: string, now: Date = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: zone, year: "numeric", month: "2-digit", day: "2-digit" }).format(now);
}

/** A zone's place name (Toronto for America/Toronto): its key under App.clock.zones. */
export type ZoneName = TimeZone extends `America/${infer N}` ? N : never;

export function zoneName(zone: TimeZone): ZoneName {
  return zone.slice("America/".length) as ZoneName;
}

/**
 * A calendar day (YYYY-MM-DD) in the reader's words, never moved by a
 * time zone. format is next-intl's formatter, on the server or not.
 */
export function dayText(format: { dateTime: (d: Date, o: { dateStyle: "medium"; timeZone: "UTC" }) => string }, day: string): string {
  return format.dateTime(new Date(`${day}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
}
