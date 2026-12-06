import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { CasesView } from "@/components/cases/cases-view";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { filtersFrom, listQuery } from "@/lib/cases/cases";
import { loadCaseTeam, loadTopics } from "@/lib/cases/server";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createTopic, deleteTopic } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("casework")} — Writ` };
}

// The workspace's cases. Filters ride in the URL: status, topic, assignee
// and needing attention, as ids and codes only.
export default async function CaseworkPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.casework");
  const title = (
    <PageTitle
      title={tn("nav.casework")}
      description={tn("about.casework")}
      action={
        can(ws.current.role, "case.write") && (
          <Link href="/app/casework/email" className={buttonStyles({ variant: "secondary" })}>
            {t("email")}
          </Link>
        )
      }
    />
  );
  if (!can(ws.current.role, "case.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const filters = filtersFrom(await searchParams);
  const me = await getMe(ws.session);
  if (!me.ok) redirectForProblem(me.problem, ws.session, locale);
  const [topics, team, got] = await Promise.all([
    loadTopics(ctx),
    loadCaseTeam(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases", { params: { path: { tenant_id: ws.current.id }, query: listQuery(filters, me.data.id) } })),
  ]);
  const page = orProblem(got, ctx);

  return (
    <div>
      {title}
      {page ? (
        <CasesView
          cases={page.data}
          nextCursor={page.page.next_cursor ?? null}
          filters={filters}
          topics={topics}
          team={team}
          canOpen={can(ws.current.role, "case.write")}
          canManageTopics={can(ws.current.role, "topic.manage")}
          createTopic={createTopic}
          deleteTopic={deleteTopic}
        />
      ) : (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      )}
    </div>
  );
}
