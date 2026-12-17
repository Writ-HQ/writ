import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Input, Select } from "@/components/app/field";
import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { BILLING_STATUSES, WORKSPACE_KINDS, workspaceFilterParams, workspaceFilters } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("workspaces")} | Writ` };
}

// Every workspace, newest first (decision 0077): facts about each, never
// what is inside. The filters and the cursor ride in the URL; the cursor
// holds an id only, and the search is part of a name, not personal data.
export default async function AdminWorkspacesPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.workspaces");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const tb = await getTranslations("App.billing.status");
  const filters = workspaceFilters(await searchParams);
  const got = await callApi(() => api.GET("/v1/admin/workspaces", { params: { query: { limit: LIST_PAGE, ...filters } } }));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  const kept = workspaceFilterParams(filters);
  if (filters.cursor) kept.set("after", filters.cursor);
  const suspended = filters.suspended === undefined ? "" : filters.suspended ? "yes" : "no";

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <form method="get" className="mt-5 flex flex-wrap items-end gap-3 text-[15px]">
        <label className="flex w-full flex-col gap-1 sm:w-64">
          <span className="text-muted">{t("search")}</span>
          <Input type="search" name="q" defaultValue={filters.q ?? ""} maxLength={100} placeholder={t("searchPlaceholder")} />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("kind")}</span>
          <Select name="kind" defaultValue={filters.kind ?? ""}>
            <option value="">{t("anyKind")}</option>
            {WORKSPACE_KINDS.map((k) => (
              <option key={k} value={k}>
                {tk(k)}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("plan")}</span>
          <Select name="plan" defaultValue={filters.billing_status ?? ""}>
            <option value="">{t("anyPlan")}</option>
            {BILLING_STATUSES.map((s) => (
              <option key={s} value={s}>
                {tb(s)}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("suspension")}</span>
          <Select name="suspended" defaultValue={suspended}>
            <option value="">{t("either")}</option>
            <option value="yes">{t("onlySuspended")}</option>
            <option value="no">{t("notSuspended")}</option>
          </Select>
        </label>
        <button type="submit" className={buttonStyles({})}>
          {t("filter")}
        </button>
      </form>

      <div className="mt-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <div className="overflow-x-auto rounded-[20px] bg-white ring-1 ring-line">
            <table className="w-full min-w-[640px] text-left text-[15px]">
              <thead className="text-[13.5px] text-muted">
                <tr className="border-b border-line">
                  <th className="px-5 py-3 font-medium">{t("columns.name")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.kind")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.plan")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.members")}</th>
                  <th className="px-5 py-3 font-medium">{t("columns.created")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {got.data.data.map((w) => (
                  <tr key={w.id}>
                    <td className="px-5 py-3">
                      <Link href={`/app/admin/workspaces/${w.id}`} className="font-medium hover:underline">
                        {w.name}
                      </Link>
                      <span className="block text-[14px] text-muted">{w.slug}</span>
                    </td>
                    <td className="px-3 py-3">{tk(w.kind)}</td>
                    <td className="px-3 py-3">
                      {tb(w.billing.status)}
                      {w.billing.suspended_at ? (
                        <span className="ml-2 rounded-full bg-warning/15 px-2 py-0.5 text-[13.5px] font-medium">{t("suspended")}</span>
                      ) : w.billing.read_only ? (
                        <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[13.5px] text-muted">{t("readOnly")}</span>
                      ) : null}
                    </td>
                    <td className="px-3 py-3 tabular-nums">{t("members", { count: w.members })}</td>
                    <td className="px-5 py-3 text-muted tabular-nums">{format.dateTime(new Date(w.created_at), { dateStyle: "medium", timeZone: "America/Toronto" })}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {got.ok && <Pager className="mt-4" path={`/${locale}/app/admin/workspaces`} params={kept} nextCursor={got.data.page.next_cursor} />}
      </div>
    </div>
  );
}
