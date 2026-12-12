import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { PersonPicker } from "@/components/app/person-picker";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { EventActions, EventLinks } from "@/components/events/event-actions";
import { AddChosen, Rsvps } from "@/components/events/rsvps";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { loadMailSettings } from "@/lib/email/server";
import { eventDescription, eventTimes, eventTitle, hasStarted, isOpen, placesLeft } from "@/lib/events/events";
import { loadRsvps } from "@/lib/events/server";
import { fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "../../contacts/actions";
import { addToEvent, cancelEvent, deleteEvent, setRsvpStatus, updateEvent } from "../actions";

type Props = {
  params: Promise<{ locale: string; id: string }>;
  searchParams: Promise<{ add?: string | string[] }>;
};

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.events");
  return { title: `${t("metaTitle")} — Writ` };
}

// Read outside the component: the time is taken once per request, and lint
// keeps impure calls such as new Date() out of the render itself.
const rightNow = () => new Date();

// One event: when and where, its page's links when public, and everyone
// who answered, with adding people, the waitlist and checking in.
export default async function EventPage({ params, searchParams }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.events");
  if (!can(role, "event.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/events/{event_id}", {
      params: { path: { tenant_id: ws.current.id, event_id: id } },
    }),
  );
  if (!got.ok && got.status === 404) notFound();
  const event = orProblem(got, ctx);
  if (!event) throw new Error("event: could not be loaded");

  const now = rightNow();
  const write = can(role, "event.write");
  const open = isOpen(event, now);
  const adding = write && open && can(role, "person.read");
  const { add } = await searchParams;
  const addId = adding && typeof add === "string" && isId(add) ? add : null;
  const [rsvps, chosen, mail] = await Promise.all([
    loadRsvps(ctx, id),
    addId
      ? callApi(() =>
          ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", {
            params: { path: { tenant_id: ws.current.id, person_id: addId } },
          }),
        )
      : null,
    write && open ? loadMailSettings(ctx) : null,
  ]);
  const format = await getFormatter();
  const zone = ws.current.timeZone;
  const description = eventDescription(event, locale);
  const left = placesLeft(event);
  const full = left === 0;

  return (
    <div>
      <Link href="/app/events" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-[26px] font-semibold tracking-[-0.02em]">{eventTitle(event, locale)}</h1>
          <p className="mt-1 text-[14px] text-muted">{eventTimes(format, event, zone)}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {write && event.cancelled_at === null && hasStarted(event, now) && (
            <Link href={`/app/events/${event.id}/check-in`} className={buttonStyles({ variant: "primary" })}>
              {t("checkIn.open")}
            </Link>
          )}
          <EventActions
            event={event}
            timeZone={zone}
            today={todayIn(zone)}
            can={{
              edit: write && open,
              cancel: write && open,
              remove: can(role, "event.manage"),
              notify: mail?.configured ?? true,
            }}
            actions={{
              update: updateEvent,
              cancel: cancelEvent,
              remove: deleteEvent,
            }}
          />
        </div>
      </div>

      {event.cancelled_at && (
        <p role="status" className="mt-4 rounded-[10px] bg-bad/[0.06] px-3.5 py-2.5 text-[13.5px] text-bad">
          {t("cancelledOn", {
            date: format.dateTime(new Date(event.cancelled_at), {
              dateStyle: "medium",
              timeZone: zone,
            }),
          })}
        </p>
      )}

      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)]">
        <div className="flex flex-col gap-5">
          <Card title={t("details")}>
            <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)] gap-x-4 gap-y-2 text-[13.5px]">
              <dt className="text-muted">{t("place")}</dt>
              <dd>{event.place || t("noPlace")}</dd>
              <dt className="text-muted">{t("online")}</dt>
              <dd className="break-all">{event.online_url || t("noOnline")}</dd>
              <dt className="text-muted">{t("going")}</dt>
              <dd className="tabular-nums">
                {event.capacity === null
                  ? t("goingNoLimit", { going: event.going })
                  : t("goingOf", {
                      going: event.going,
                      capacity: event.capacity,
                    })}
              </dd>
              <dt className="text-muted">{t("waitlist")}</dt>
              <dd className="tabular-nums">{t("waitlistCount", { count: event.waitlisted })}</dd>
              <dt className="text-muted">{t("page")}</dt>
              <dd>{event.public ? t("pageOpen") : t("pageClosed")}</dd>
            </dl>
            {event.online_url && <p className="mt-3 text-[12.5px] text-muted">{t("onlineHint")}</p>}
            {description && <p className="mt-4 text-[13.5px] leading-[1.55] whitespace-pre-line text-ink/85">{description}</p>}
          </Card>
          {event.public && event.cancelled_at === null && (
            <Card title={t("links.title")} hint={t("links.hint")}>
              <EventLinks
                eventKey={event.public_key}
                titles={{
                  en: eventTitle(event, "en"),
                  fr: eventTitle(event, "fr"),
                }}
              />
            </Card>
          )}
        </div>
        <Card title={t("rsvps.title")} hint={t("rsvps.hint")}>
          <div className="flex flex-col gap-5">
            {adding &&
              (chosen?.ok ? (
                <AddChosen eventId={event.id} personId={chosen.data.id} name={fullName(chosen.data) ?? t("rsvps.unnamed")} full={full} add={addToEvent} />
              ) : (
                <div className="flex flex-col gap-2">
                  <p className="text-[13px] font-medium text-ink/80">{t("rsvps.find")}</p>
                  {full && <p className="text-[12.5px] text-muted">{t("rsvps.fullHint")}</p>}
                  {chosen && <p className="text-[13px] text-bad">{t("rsvps.personGone")}</p>}
                  <PersonPicker search={searchPeople} hrefPrefix={`/app/events/${event.id}?add=`} />
                </div>
              ))}
            {rsvps === null ? (
              <LoadError title={t("rsvps.loadError")} body={t("loadErrorBody")} />
            ) : (
              <Rsvps event={event} rsvps={rsvps} now={now.toISOString()} canWrite={write} setStatus={setRsvpStatus} />
            )}
          </div>
        </Card>
      </div>
    </div>
  );
}
