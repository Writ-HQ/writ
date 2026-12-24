import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AskBox } from "@/components/ask/ask-box";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { LIST_PAGE } from "@/lib/paging";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { askQuestion } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("ask")} | Writ` };
}

// Ask Writ (decision 0102): a question about the workspace's people,
// cases and tasks, and the caller's own earlier ones, which nobody else
// sees. Off until an owner or admin turns it on.
export default async function AskPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.ask");
  const title = <PageTitle title={tn("nav.ask")} description={tn("about.ask")} />;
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

  const { after } = await searchParams;
  const cursor = typeof after === "string" ? after : undefined;
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/ask", { params: { path: { tenant_id: ws.current.id }, query: { limit: LIST_PAGE, cursor } } }),
  );
  const page = orProblem(got, { ...ws, locale });
  const format = await getFormatter();

  return (
    <div className="max-w-3xl">
      {title}
      {!page ? (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      ) : (
        <>
          <Card className="mt-6">
            {page.enabled ? (
              <AskBox conversationId={null} ask={askQuestion} />
            ) : (
              <div className="flex flex-col gap-2">
                <p className="text-[15px]">{t("off")}</p>
                {can(ws.current.role, "assist.manage") ? (
                  <Link href="/app/settings/assistants" className="self-start text-[15px] font-medium underline-offset-2 hover:underline">
                    {t("turnOn")} →
                  </Link>
                ) : (
                  <p className="text-[15px] text-muted">{t("whoTurnsOn")}</p>
                )}
              </div>
            )}
          </Card>
          {page.data.length > 0 && (
            <Card className="mt-4" title={t("earlier")} hint={t("kept")}>
              <ul className="flex flex-col divide-y divide-line">
                {page.data.map((c) => (
                  <li key={c.id}>
                    <Link href={`/app/ask/${c.id}`} className="flex items-baseline justify-between gap-4 py-2.5 text-[15px] hover:text-accent">
                      <span className="min-w-0 truncate">{c.question}</span>
                      <span className="shrink-0 text-[13.5px] text-muted">
                        {format.dateTime(new Date(c.created_at), { day: "numeric", month: "short", timeZone: ws.current.timeZone })}
                      </span>
                    </Link>
                  </li>
                ))}
              </ul>
            </Card>
          )}
          <Pager className="mt-4" path={`/${locale}/app/ask`} params={new URLSearchParams(cursor ? { after: cursor } : {})} nextCursor={page.page.next_cursor} />
        </>
      )}
    </div>
  );
}
