import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { FilterChip } from "@/components/app/filter-chip";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { EventsTable } from "@/components/events/events-table";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { whenFrom, whens } from "@/lib/events/events";
import { loadEvents } from "@/lib/events/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("events")} — Writ` };
}

// Events (decision 0071): those not yet over, soonest first, or those
// over, latest first. Every kind of workspace; owners, admins and staff.
export default async function EventsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.events");
  if (!can(role, "event.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }

  const query = await searchParams;
  const when = whenFrom(query);
  const cursor = typeof query.after === "string" ? query.after : undefined;
  const page = await loadEvents({ ...ws, locale }, when, cursor);
  const kept = new URLSearchParams(when === "past" ? { when } : {});
  if (cursor) kept.set("after", cursor);

  return (
    <div>
      <PageTitle
        title={tn("nav.events")}
        description={tn("about.events")}
        action={
          can(role, "event.write") && (
            <Link href="/app/events/new" className={buttonStyles({ variant: "primary" })}>
              {t("add")}
            </Link>
          )
        }
      />
      <nav aria-label={t("whenLabel")} className="mt-6 flex flex-wrap gap-1.5">
        {whens.map((w) => (
          <FilterChip key={w} on={when === w} href={w === "past" ? "/app/events?when=past" : "/app/events"}>
            {t(`when.${w}`)}
          </FilterChip>
        ))}
      </nav>
      <Card className="mt-4">
        {page === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : page.data.length === 0 ? (
          <p className="text-[13.5px] text-muted">{t(when === "past" ? "nonePast" : "noneUpcoming")}</p>
        ) : (
          <EventsTable events={page.data} timeZone={ws.current.timeZone} />
        )}
      </Card>
      {page && <Pager className="mt-4" path={`/${locale}/app/events`} params={kept} nextCursor={page.next} />}
    </div>
  );
}
