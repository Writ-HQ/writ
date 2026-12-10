import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { SkillSettings } from "@/components/shifts/skill-settings";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { hasShifts, loadSkills } from "@/lib/shifts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createSkill, updateSkill } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.shifts.skills");
  return { title: `${t("title")} — Writ` };
}

// The skills the workspace asks volunteers for (decision 0063). Owners and admins.
export default async function SkillsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasShifts(ws)) notFound();
  const t = await getTranslations("App.shifts");
  if (!can(ws.current.role, "shift.manage")) {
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
        <PageTitle title={t("skills.title")} description={t("skills.description")} />
      </div>
      <Card className="mt-6 max-w-3xl">
        {skills === null ? <LoadError title={t("loadError")} body={t("loadErrorBody")} /> : <SkillSettings skills={skills} actions={{ create: createSkill, update: updateSkill }} />}
      </Card>
    </div>
  );
}
