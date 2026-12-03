"use client";

import { useEffect } from "react";

import { useRouter } from "@/i18n/navigation";

/** Loads the page again every few seconds while `active`: for work running in the background. */
export function RefreshWhile({ active, everyMs = 2500 }: { active: boolean; everyMs?: number }) {
  const router = useRouter();
  useEffect(() => {
    if (!active) return;
    const timer = setInterval(() => router.refresh(), everyMs);
    return () => clearInterval(timer);
  }, [active, everyMs, router]);
  return null;
}
