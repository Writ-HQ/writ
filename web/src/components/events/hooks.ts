"use client";

import { useFormatter } from "next-intl";

import { eventTimes } from "@/lib/events/events";

/** An event's days and times on the workspace's clock. */
export function useEventTimes(zone: string) {
  const format = useFormatter();
  return (e: { starts_at: string; ends_at: string }) => eventTimes(format, e, zone);
}
