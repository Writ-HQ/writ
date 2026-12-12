import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { CheckIn } from "@/components/events/check-in";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { eventTitle, hasStarted } from "@/lib/events/events";
import { loadRsvps } from "@/lib/events/server";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { setRsvpStatus } from "../../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.events.checkIn");
  return { title: `${t("title")} — Writ` };
}

const rightNow = () => new Date();

// Checking people in at the door, once the event has started: everyone
// with a place, by name, one button each (event.write).
export default async function CheckInPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.events");
  if (!can(ws.current.role, "event.write")) {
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
  const rsvps = await loadRsvps(ctx, id);

  return (
    <div className="mx-auto max-w-xl">
      <Link href={`/app/events/${event.id}`} className="text-[13px] text-muted hover:text-ink">
        ← {eventTitle(event, locale)}
      </Link>
      <h1 className="mt-3 text-[24px] font-semibold tracking-[-0.02em]">{t("checkIn.title")}</h1>
      <Card className="mt-5">
        {event.cancelled_at ? (
          <p className="text-[13.5px] text-muted">{t("checkIn.cancelled")}</p>
        ) : !hasStarted(event, now) ? (
          <p className="text-[13.5px] text-muted">{t("checkIn.notYet")}</p>
        ) : rsvps === null ? (
          <LoadError title={t("rsvps.loadError")} body={t("loadErrorBody")} />
        ) : (
          <CheckIn event={event} rsvps={rsvps} now={now.toISOString()} setStatus={setRsvpStatus} />
        )}
      </Card>
    </div>
  );
}
