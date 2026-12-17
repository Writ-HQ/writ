import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.breaches");
  return { title: `${t("title")} | Writ` };
}

// The workspace's breach records, for its owners (decision 0070): open
// ones first, then the latest. Each opens to its five steps.
export default async function BreachesPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.breaches");
  if (!can(ws.current.role, "breach.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const sp = await searchParams;
  const after = Array.isArray(sp.after) ? sp.after[0] : sp.after;
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/breaches", { params: { path: { tenant_id: ws.current.id }, query: { limit: LIST_PAGE, ...(after ? { cursor: after } : {}) } } }),
  );
  const page = orProblem(got, { ...ws, locale });
  const format = await getFormatter();
  const day = (iso: string) => format.dateTime(new Date(`${iso}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
  const kept = new URLSearchParams();
  if (after) kept.set("after", after);

  return (
    <div>
      <Link href="/app/settings" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle
          title={t("title")}
          description={t("intro")}
          action={
            <div className="flex flex-wrap gap-2">
              <Link href="/app/settings/breaches/register" className={buttonStyles({})}>
                {t("printRegister")}
              </Link>
              <Link href="/app/settings/breaches/new" className={buttonStyles({ variant: "primary" })}>
                {t("report")}
              </Link>
            </div>
          }
        />
      </div>
      <p className="mt-3 max-w-2xl text-[14px] leading-[1.5] text-muted">{t("disclaimer")}</p>
      <div className="mt-6">
        {!page ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : page.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <ul className="divide-y divide-line rounded-[20px] bg-white text-[15px] ring-1 ring-line">
            {page.data.map((b) => (
              <li key={b.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3">
                <span className="text-muted tabular-nums">{t("number", { number: b.number })}</span>
                <Link href={`/app/settings/breaches/${b.id}`} className="min-w-0 flex-1 font-medium hover:underline">
                  {b.title}
                </Link>
                <span className="text-muted">{t("discovered", { date: day(b.discovered_on) })}</span>
                <span className={b.real_risk ? "text-bad" : "text-muted"}>
                  {t(`decisions.${b.real_risk === null ? "undecided" : b.real_risk ? "yes" : "no"}`)}
                </span>
                <span className={b.status === "open" ? "font-medium" : "text-muted"}>{t(`statuses.${b.status}`)}</span>
              </li>
            ))}
          </ul>
        )}
        {page && <Pager className="mt-4" path={`/${locale}/app/settings/breaches`} params={kept} nextCursor={page.page.next_cursor} />}
      </div>
    </div>
  );
}
