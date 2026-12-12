"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Input } from "@/components/app/field";
import { checkInList, nextStatuses, type Event, type Rsvp } from "@/lib/events/events";
import { fullName } from "@/lib/people/people";

import { RsvpPill } from "./events-table";
import { AnswerButtons, type SetStatus } from "./rsvps";

/**
 * Checking people in at the door: everyone with a place, by name, with a
 * box to find someone and one button each. Made for a phone held at the
 * entrance.
 */
export function CheckIn({ event, rsvps, now, setStatus }: { event: Event; rsvps: Rsvp[]; now: string; setStatus: SetStatus }) {
  const t = useTranslations("App.events.checkIn");
  const tr = useTranslations("App.events.rsvps");
  const locale = useLocale();
  const [find, setFind] = useState("");
  const at = new Date(now);
  const name = (r: Rsvp) => fullName(r.person) ?? tr("unnamed");
  const all = checkInList(rsvps, name, locale);
  const wanted = find.trim().toLocaleLowerCase(locale);
  const shown = wanted ? all.filter((r) => name(r).toLocaleLowerCase(locale).includes(wanted)) : all;
  const arrived = all.filter((r) => r.status === "attended").length;

  return (
    <div className="flex flex-col gap-4">
      <p className="text-[13.5px] text-muted" aria-live="polite">
        {t("count", { arrived, total: all.length })}
      </p>
      <Input type="search" aria-label={t("find")} placeholder={t("find")} value={find} onChange={(e) => setFind(e.target.value)} autoComplete="off" />
      {all.length === 0 ? (
        <p className="text-[13.5px] text-muted">{t("none")}</p>
      ) : shown.length === 0 ? (
        <p className="text-[13.5px] text-muted">{t("noMatch")}</p>
      ) : (
        <ul role="list" className="flex flex-col divide-y divide-line text-[14px]">
          {shown.map((r) => (
            <li key={r.id} className="flex items-center justify-between gap-3 py-3">
              <span className="flex min-w-0 flex-wrap items-center gap-2">
                <span className="font-medium">{name(r)}</span>
                <RsvpPill status={r.status} />
              </span>
              <AnswerButtons
                eventId={event.id}
                rsvp={r}
                options={nextStatuses(r, event, at)}
                setStatus={setStatus}
                only={r.status === "going" ? ["attended", "no_show"] : ["going"]}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
