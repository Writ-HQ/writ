import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { EventForm } from "@/components/events/event-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

import { createEvent } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.events");
  return { title: `${t("newTitle")} — Writ` };
}

// A new event: what, when and where, how many places, and whether the
// public may answer on its page.
export default async function NewEventPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.events");
  if (!can(ws.current.role, "event.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }

  return (
    <div>
      <Link href="/app/events" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <Card className="mt-6 max-w-3xl">
        <EventForm event={null} timeZone={ws.current.timeZone} today={todayIn(ws.current.timeZone)} create={createEvent} />
      </Card>
    </div>
  );
}
