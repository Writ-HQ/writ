import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { TemplatesView } from "@/components/email/templates-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { cursorFrom, listQuery } from "@/lib/email/email";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { startFromTemplate } from "../actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.email.templates");
  return { title: `${t("title")} | Writ` };
}

// The workspace's mail templates (decision 0050), newest first.
export default async function TemplatesPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.email");
  if (!can(ws.current.role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const cursor = cursorFrom(await searchParams);
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mail-templates", { params: { path: { tenant_id: ws.current.id }, query: listQuery(cursor) } }));
  const page = orProblem(got, { ...ws, locale });

  return (
    <div>
      <Link href="/app/email" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle
          title={t("templates.title")}
          description={t("templates.description")}
          action={
            <Link href="/app/email/templates/new" className={buttonStyles({ variant: "primary" })}>
              {t("templates.new")}
            </Link>
          }
        />
      </div>
      <div className="mt-6">
        {page ? (
          <TemplatesView templates={page.data} nextCursor={page.page.next_cursor ?? null} start={startFromTemplate} />
        ) : (
          <LoadError title={t("templates.loadError")} body={t("loadErrorBody")} />
        )}
      </div>
    </div>
  );
}
