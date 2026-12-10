import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { ShiftForm } from "@/components/shifts/shift-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { hasShifts, loadSkills } from "@/lib/shifts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

import { createShift } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.shifts");
  return { title: `${t("newTitle")} — Writ` };
}

// A new shift: what, when and where, how many people, and whether the
// public may ask for a place on its page.
export default async function NewShiftPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasShifts(ws)) notFound();
  const t = await getTranslations("App.shifts");
  if (!can(ws.current.role, "shift.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const skills = await loadSkills({ ...ws, locale });

  return (
    <div>
      <Link href="/app/shifts" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <Card className="mt-6 max-w-3xl">
        {skills === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <ShiftForm shift={null} skills={skills} timeZone={ws.current.timeZone} today={todayIn(ws.current.timeZone)} create={createShift} />
        )}
      </Card>
    </div>
  );
}
