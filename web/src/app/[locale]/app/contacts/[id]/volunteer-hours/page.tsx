import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { HoursList } from "@/components/shifts/volunteering-card";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { hasShifts, loadHours } from "@/lib/shifts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

import { changeHours, deleteHours, logHours } from "../../../shifts/actions";

type Props = { params: Promise<{ locale: string; id: string }>; searchParams: Promise<{ after?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  // The person's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.shifts.volunteering");
  return { title: `${t("hoursTitle")} — Writ` };
}

// Every hour a person gave as a volunteer (decision 0063), fifty to a
// page, latest first: the person page shows only the latest 20.
export default async function VolunteerHoursPage({ params, searchParams }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasShifts(ws)) notFound();
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.shifts.volunteering");
  if (!can(role, "shift.read") || !can(role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const person = orProblem(got, ctx);
  if (!person) throw new Error("person: could not be loaded");
  const { after } = await searchParams;
  const cursor = typeof after === "string" ? after : undefined;
  const page = await loadHours(ctx, id, cursor);
  const tp = await getTranslations("App.person");
  const name = fullName(person) ?? tp("unnamed");
  const kept = new URLSearchParams(cursor ? { after: cursor } : {});

  return (
    <div>
      <Link href={`/app/contacts/${id}`} className="text-[13px] text-muted hover:text-ink">
        ← {name}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("hoursTitle")} description={t("hoursDescription", { name })} />
      </div>
      <Card className="mt-6 max-w-3xl">
        {page === null ? (
          <LoadError title={t("hoursError")} body={t("hoursErrorBody")} />
        ) : (
          <HoursList personId={id} hours={page.data} today={todayIn(ws.current.timeZone)} canWrite={can(role, "shift.write")} actions={{ logHours, changeHours, deleteHours }} />
        )}
      </Card>
      {page && <Pager className="mt-4 max-w-3xl" path={`/${locale}/app/contacts/${id}/volunteer-hours`} params={kept} nextCursor={page.next} />}
    </div>
  );
}
