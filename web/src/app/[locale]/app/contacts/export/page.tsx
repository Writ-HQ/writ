import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { RefreshWhile } from "@/components/app/refresh-while";
import { NoAccess } from "@/components/app/states";
import { Exports } from "@/components/exports/exports";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { anyPreparing } from "@/lib/exports/exports";
import { loadLists, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createExport } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ problem?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.exports");
  return { title: `${t("title")} — Writ` };
}

// Exporting people as a spreadsheet: owners and admins only. Each file is
// for the person who asked, for 24 hours (decision 0020).
export default async function ExportsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.exports");
  if (!can(ws.current.role, "export.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [lists, got, me] = await Promise.all([
    loadLists(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/exports", { params: { path: { tenant_id: ws.current.id }, query: { limit: 20 } } })),
    getMe(ws.session),
  ]);
  const exports = orProblem(got, ctx)?.data ?? null;
  const { problem } = await searchParams;

  return (
    <div>
      <Link href="/app/contacts" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={ws.current.kind === "office" ? `${t("description")} ${t("officeNote")}` : t("description")} />
      </div>
      <RefreshWhile active={exports !== null && anyPreparing(exports)} />
      <Exports
        lists={lists}
        exports={exports}
        myUserId={me.ok ? me.data.id : null}
        problem={problem === "gone" || problem === "unavailable" ? problem : null}
        create={createExport}
      />
    </div>
  );
}
