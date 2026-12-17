import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, ERROR_SERVICES, ERROR_STATUSES, errorFilterParams, errorFilters, errorWhere, type ErrorFilters } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("errors")} | Writ` };
}

// Errors (decision 0080): Writ's own record of what went wrong in the API,
// the worker and the web app's server, grouped, last seen first. Open
// ones unless the URL says otherwise. Each error's type, where it
// happened and how often: never its message or what was asked.
export default async function AdminErrorsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.errors");
  const f = errorFilters(await searchParams);
  const got = await callApi(() =>
    api.GET("/v1/admin/errors", {
      params: { query: { limit: LIST_PAGE, ...(f.status ? { status: f.status } : {}), ...(f.service ? { service: f.service } : {}), ...(f.cursor ? { cursor: f.cursor } : {}) } },
    }),
  );
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const href = (change: Partial<ErrorFilters>) => {
    const q = errorFilterParams({ status: f.status, service: f.service, ...change }).toString();
    return q ? `/app/admin/errors?${q}` : "/app/admin/errors";
  };
  const kept = errorFilterParams(f);
  if (f.cursor) kept.set("after", f.cursor);
  const statuses = [...ERROR_STATUSES.map((s) => ({ key: s, label: t(`statuses.${s}`), on: f.status === s, href: href({ status: s }) })), { key: "all", label: t("all"), on: !f.status, href: href({ status: undefined }) }];
  const services = [{ key: "any", label: t("anyService"), on: !f.service, href: href({ service: undefined }) }, ...ERROR_SERVICES.map((s) => ({ key: s, label: t(`services.${s}`), on: f.service === s, href: href({ service: s }) }))];

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <div className="mt-4 flex flex-col gap-2">
        <Filters label={t("filterStatus")} items={statuses} />
        <Filters label={t("filterService")} items={services} />
      </div>
      <div className="mt-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={f.status === "open" && !f.service ? t("noneBody") : t("noneHere")} />
        ) : (
          <div className="overflow-x-auto rounded-[20px] bg-white ring-1 ring-line">
            <table className="w-full min-w-[760px] text-left text-[15px]">
              <thead className="text-[13.5px] text-muted">
                <tr className="border-b border-line">
                  <th className="px-5 py-3 font-medium">{t("columns.error")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.service")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.status")}</th>
                  <th className="px-3 py-3 text-right font-medium">{t("columns.occurrences")}</th>
                  <th className="px-5 py-3 font-medium">{t("columns.lastSeen")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {got.data.data.map((e) => (
                  <tr key={e.id}>
                    <td className="max-w-[28rem] px-5 py-3 break-words">
                      <Link href={`/app/admin/errors/${e.id}`} className="font-medium hover:underline">
                        <code className="text-[14px]">{e.type}</code>
                      </Link>
                      {e.level === "panic" && <span className="ml-2 rounded-full bg-red-50 px-2 py-0.5 text-[13px] text-red-700">{t("panic")}</span>}
                      {e.summary && <span className="ml-2 text-muted">{e.summary}</span>}
                      <span className="block text-[14px] text-muted">{errorWhere(e) || t("nowhere")}</span>
                    </td>
                    <td className="px-3 py-3">{t(`services.${e.service}`)}</td>
                    <td className="px-3 py-3">
                      <span className={e.status === "open" ? "font-medium text-red-700" : "text-muted"}>{t(`statuses.${e.status}`)}</span>
                    </td>
                    <td className="px-3 py-3 text-right tabular-nums">
                      {format.number(e.occurrences)}
                      <span className="block text-[14px] text-muted">{t("lastDay", { count: e.last_day })}</span>
                    </td>
                    <td className="px-5 py-3 text-muted tabular-nums">
                      <time dateTime={e.last_seen_at}>{when(e.last_seen_at)}</time>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {got.ok && <Pager className="mt-4" path={`/${locale}/app/admin/errors`} params={kept} nextCursor={got.data.page.next_cursor} />}
      </div>
    </div>
  );
}

function Filters({ label, items }: { label: string; items: { key: string; label: string; on: boolean; href: string }[] }) {
  return (
    <nav aria-label={label} className="flex flex-wrap gap-2">
      {items.map((i) => (
        <Link
          key={i.key}
          href={i.href}
          aria-current={i.on ? "page" : undefined}
          className={`press rounded-full px-3 py-1 text-[14.5px] ring-1 ${i.on ? "bg-ink text-white ring-ink" : "bg-white ring-line hover:bg-panel"}`}
        >
          {i.label}
        </Link>
      ))}
    </nav>
  );
}
