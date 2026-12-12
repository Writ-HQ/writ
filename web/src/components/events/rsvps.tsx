"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { nextStatuses, sortRsvps, type Event, type Rsvp, type RsvpStatus } from "@/lib/events/events";
import { fullName } from "@/lib/people/people";

import { RsvpPill } from "./events-table";

export type SetStatus = (locale: string, eventId: string, rsvpId: string, to: unknown) => Promise<ActionResult>;

/**
 * Everyone who answered an event: those with a place, then the waitlist
 * in the order it fills, then those who cancelled, with what can be done
 * with each answer. `now` is when the page was made, so the buttons match
 * what the server saw.
 */
export function Rsvps({ event, rsvps, now, canWrite, setStatus }: { event: Event; rsvps: Rsvp[]; now: string; canWrite: boolean; setStatus: SetStatus }) {
  const t = useTranslations("App.events.rsvps");
  const format = useFormatter();
  const at = new Date(now);
  if (rsvps.length === 0) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  const day = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium" });
  return (
    <ul role="list" className="flex flex-col divide-y divide-line text-[13.5px]">
      {sortRsvps(rsvps).map((r) => (
        <li key={r.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5 first:pt-0 last:pb-0">
          <div className="min-w-0 flex-1">
            <p className="flex flex-wrap items-center gap-2">
              {r.person.deleted ? (
                <span className="text-muted">{t("deletedPerson")}</span>
              ) : (
                <Link href={`/app/contacts/${r.person.id}`} className="font-medium underline-offset-2 hover:underline">
                  {fullName(r.person) ?? t("unnamed")}
                </Link>
              )}
              <RsvpPill status={r.status} />
              {r.promoted_at && r.status === "going" && <span className="text-[12.5px] text-muted">{t("promoted", { date: day(r.promoted_at) })}</span>}
            </p>
            <p className="text-[12.5px] text-muted">
              {r.source === "public"
                ? t("fromPage", { date: day(r.created_at) })
                : t("byTeam", {
                    name: r.added_by?.display_name || t("formerMember"),
                    date: day(r.created_at),
                  })}
            </p>
          </div>
          {canWrite && !r.person.deleted && <AnswerButtons eventId={event.id} rsvp={r} options={nextStatuses(r, event, at)} setStatus={setStatus} />}
        </li>
      ))}
    </ul>
  );
}

/** The buttons that change one answer. */
export function AnswerButtons({ eventId, rsvp, options, setStatus, only }: { eventId: string; rsvp: Rsvp; options: RsvpStatus[]; setStatus: SetStatus; only?: RsvpStatus[] }) {
  const t = useTranslations("App.events.rsvps");
  const locale = useLocale();
  const run = useAction(setStatus);
  const [doing, setDoing] = useState<RsvpStatus | null>(null);
  const name = fullName(rsvp.person) ?? t("unnamed");
  const shown = only ? options.filter((o) => only.includes(o)) : options;
  return (
    <div className="flex flex-wrap gap-1.5">
      {shown.map((to) => {
        // Back to going from came or didn't come takes the mark away.
        const word = to === "going" && (rsvp.status === "attended" || rsvp.status === "no_show") ? "unmark" : to;
        return (
          <Button
            key={to}
            size="sm"
            variant={to === "attended" ? "primary" : "secondary"}
            pending={run.pending && doing === to}
            disabled={run.pending}
            aria-label={t(`toLabel.${word}`, { name })}
            onClick={async () => {
              setDoing(to);
              await run.run([locale, eventId, rsvp.id, to], t(`toDone.${word}`, { name }), { conflict: t("cannot"), event_full: t("fullNow") });
              setDoing(null);
            }}
          >
            {t(`to.${word}`)}
          </Button>
        );
      })}
    </div>
  );
}

/**
 * Adding the person chosen with the search: a confirmation, since the
 * search link only names them. When the event is full, they can go on
 * the waitlist instead.
 */
export function AddChosen({
  eventId,
  personId,
  name,
  full,
  add,
}: {
  eventId: string;
  personId: string;
  name: string;
  full: boolean;
  add: (locale: string, eventId: string, personId: string, waitlist: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.events.rsvps");
  const locale = useLocale();
  const router = useRouter();
  const run = useAction(add);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 text-[13.5px]">
      <p>{full ? t("chosenFull", { name }) : t("chosen", { name })}</p>
      <div className="flex gap-2">
        <Button onClick={() => router.replace(`/app/events/${eventId}`)}>{t("notThem")}</Button>
        <Button
          variant="primary"
          pending={run.pending}
          onClick={async () => {
            const got = await run.run([locale, eventId, personId, full], full ? t("waitlistedDone", { name }) : t("added", { name }), {
              conflict: t("cannotAdd"),
              event_full: t("fullNow"),
            });
            if (got.ok) router.replace(`/app/events/${eventId}`);
          }}
        >
          {full ? t("addToWaitlist") : t("add")}
        </Button>
      </div>
    </div>
  );
}
