import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { ReportForm } from "@/components/breaches/breach-forms";
import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

import { reportBreach } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.breaches.new");
  return { title: `${t("metaTitle")} | Writ` };
}

// Anyone on the team reports a possible breach (decision 0070). The owners
// are emailed; an owner goes on to the record, anyone else is thanked.
export default async function ReportBreachPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.breaches");
  if (!can(ws.current.role, "breach.report")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const manages = can(ws.current.role, "breach.manage");
  return (
    <div>
      <Link href={manages ? "/app/settings/breaches" : "/app/settings"} className="text-[14.5px] text-muted hover:text-ink">
        ← {manages ? t("backToList") : t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("new.title")} description={t("new.intro")} />
      </div>
      <div className="mt-6">
        <ReportForm report={reportBreach} today={todayIn(ws.current.timeZone)} opensRecord={manages} />
      </div>
    </div>
  );
}
