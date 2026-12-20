import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { AssistantList } from "@/components/settings/assistants";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { setAssistant } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.assistants");
  return { title: `${t("title")} | Writ` };
}

// The workspace's AI assistants, for owners and admins (decision 0094):
// each is off until one of them turns it on here.
export default async function AssistantsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.assistants");
  if (!can(ws.current.role, "assist.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const assistants = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/assistants", { params: { path: { tenant_id: ws.current.id } } }));

  return (
    <div>
      <Link href="/app/settings" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} />
      </div>
      <p className="mt-3 max-w-2xl text-[14.5px] text-muted">{t("privacy")}</p>
      <div className="mt-6">
        {assistants.ok ? <AssistantList assistants={assistants.data.data} save={setAssistant} /> : <LoadError title={t("loadError")} body={t("loadErrorBody")} />}
      </div>
      <p className="mt-6 text-[15px]">
        <Link href="/app/settings/assistants/briefing" className="font-medium underline-offset-2 hover:underline">
          {t("briefingLink")} →
        </Link>
      </p>
    </div>
  );
}
