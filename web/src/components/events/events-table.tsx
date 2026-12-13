"use client";

import { useLocale, useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { eventTitle, placesLeft, type Event, type RsvpStatus } from "@/lib/events/events";

import { useEventTimes } from "./hooks";

/** An answer's status as a small pill. */
export function RsvpPill({ status }: { status: RsvpStatus }) {
  const t = useTranslations("App.events.status");
  const tone: Record<RsvpStatus, string> = {
    going: "bg-accent-soft text-accent-deep",
    waitlisted: "bg-warning/10 text-warning",
    attended: "bg-good/10 text-good",
    no_show: "bg-bad/10 text-bad",
    cancelled: "bg-panel text-muted",
  };
  return <span className={cn("inline-flex h-[22px] items-center rounded-full px-2 text-[13.5px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}

/** Events: what, when, where and who is going. Each opens its own page. */
export function EventsTable({ events, timeZone }: { events: Event[]; timeZone: string }) {
  const t = useTranslations("App.events.table");
  const locale = useLocale();
  const times = useEventTimes(timeZone);
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-left text-[15px]" aria-label={t("label")}>
        <thead className="text-[14px] text-muted">
          <tr className="border-b border-line">
            <th scope="col" className="py-2 pr-4 font-medium">
              {t("event")}
            </th>
            <th scope="col" className="py-2 pr-4 font-medium">
              {t("when")}
            </th>
            <th scope="col" className="py-2 pr-4 font-medium">
              {t("where")}
            </th>
            <th scope="col" className="py-2 font-medium">
              {t("going")}
            </th>
          </tr>
        </thead>
        <tbody>
          {events.map((e) => (
            <tr key={e.id} className="border-b border-line/70 last:border-0">
              <td className="py-2.5 pr-4">
                <Link href={`/app/events/${e.id}`} className="font-medium underline-offset-2 hover:underline">
                  {eventTitle(e, locale)}
                </Link>
                {e.cancelled_at && <span className="ml-2 rounded-full bg-bad/10 px-2 py-0.5 text-[13.5px] text-bad">{t("cancelled")}</span>}
                {!e.cancelled_at && e.public && <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[13.5px] text-muted">{t("public")}</span>}
              </td>
              <td className="py-2.5 pr-4 whitespace-nowrap text-ink/80">{times(e)}</td>
              <td className="max-w-[16rem] truncate py-2.5 pr-4 text-ink/80">{e.place || (e.online_url ? t("online") : "—")}</td>
              <td className="py-2.5 whitespace-nowrap tabular-nums">
                {e.capacity === null ? t("goingCount", { going: e.going }) : t("goingOf", { going: e.going, capacity: e.capacity })}
                {placesLeft(e) === 0 && <span className="ml-2 text-[13.5px] text-muted">{t("full")}</span>}
                {e.waitlisted > 0 && <span className="ml-2 text-[13.5px] text-muted">{t("waitlisted", { count: e.waitlisted })}</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
