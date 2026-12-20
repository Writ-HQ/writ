import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { Briefing } from "@/components/settings/briefing";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { dismissBriefing, sendBriefing, writeBriefing } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.assistants.briefing");
  return { title: `${t("title")} | Writ` };
}

// The weekly briefing (decision 0097), for owners and admins: read it,
// change it, and send it to the owners.
export default async function BriefingPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.assistants.briefing");
  if (!can(ws.current.role, "assist.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/suggestions", {
      params: { path: { tenant_id: ws.current.id }, query: { assistant: "briefing", limit: 1 } },
    }),
  );
  const latest = got.ok ? (got.data.data[0] ?? null) : null;

  return (
    <div>
      <Link href="/app/settings/assistants" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} />
      </div>
      <div className="mt-6 max-w-3xl">
        <Card title={t("thisWeek")}>
          <Briefing key={latest?.id ?? "none"} latest={latest} write={writeBriefing} send={sendBriefing} dismiss={dismissBriefing} />
        </Card>
      </div>
    </div>
  );
}
