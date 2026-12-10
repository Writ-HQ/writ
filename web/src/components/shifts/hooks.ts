"use client";

import { useFormatter, useTranslations } from "next-intl";

import { hoursAndMinutes, shiftTimes } from "@/lib/shifts/shifts";

/** A shift's day and times on the workspace's clock. */
export function useShiftTimes(zone: string) {
  const format = useFormatter();
  return (s: { starts_at: string; ends_at: string }) => shiftTimes(format, s, zone);
}

/** A length in minutes as the reader says it: "2 h 30 min". */
export function useLength() {
  const t = useTranslations("App.shifts");
  return (minutes: number) => {
    const { h, m } = hoursAndMinutes(minutes);
    return t("length", { h, m });
  };
}
