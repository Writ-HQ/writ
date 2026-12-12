"use client";

import { useLocale, useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import { eventTitle, type PersonEvent } from "@/lib/events/events";

import { RsvpPill } from "./events-table";
import { useEventTimes } from "./hooks";

/** A person's latest answers to events, each linking to its event. */
export function PersonEvents({ events, more, timeZone }: { events: PersonEvent[]; more: boolean; timeZone: string }) {
  const t = useTranslations("App.events.person");
  const locale = useLocale();
  const times = useEventTimes(timeZone);
  if (events.length === 0) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  return (
    <div className="flex flex-col gap-3">
      <ul role="list" className="flex flex-col divide-y divide-line text-[13.5px]">
        {events.map((e) => (
          <li key={e.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2 first:pt-0 last:pb-0">
            <div className="min-w-0">
              {e.event_deleted ? (
                <span className="text-muted">{t("deleted", { title: eventTitle(e, locale) })}</span>
              ) : (
                <Link href={`/app/events/${e.event_id}`} className="font-medium underline-offset-2 hover:underline">
                  {eventTitle(e, locale)}
                </Link>
              )}
              <p className="text-[12.5px] text-muted">
                {times(e)}
                {e.event_cancelled && ` · ${t("cancelled")}`}
              </p>
            </div>
            <RsvpPill status={e.status} />
          </li>
        ))}
      </ul>
      {more && <p className="text-[12.5px] text-muted">{t("more")}</p>}
    </div>
  );
}
