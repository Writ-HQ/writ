import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AccountList } from "@/components/admin/account-list";
import { buttonStyles } from "@/components/app/button";
import { Select } from "@/components/app/field";
import { Pager } from "@/components/app/pager";
import { LoadError } from "@/components/app/states";
import { routing } from "@/i18n/routing";
import { ACCOUNT_STATUSES, accountFilterParams, accountFilters } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { searchAccounts } from "./actions";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("accounts")} | Writ` };
}

// Every account, newest first (decision 0078): who, whether they can sign
// in, and how many workspaces they are on. The filters and the cursor ride
// in the URL; a search, which names people, goes through a server action.
export default async function AdminAccountsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.accounts");
  const filters = accountFilters(await searchParams);
  const got = await callApi(() => api.GET("/v1/admin/accounts", { params: { query: { limit: LIST_PAGE, ...filters } } }));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const kept = accountFilterParams(filters);
  if (filters.cursor) kept.set("after", filters.cursor);
  const admin = filters.platform_admin === undefined ? "" : filters.platform_admin ? "yes" : "no";
  const workspace = filters.no_workspace === undefined ? "" : filters.no_workspace ? "none" : "some";

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <form method="get" className="mt-5 flex flex-wrap items-end gap-3 text-[15px]">
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("status")}</span>
          <Select name="status" defaultValue={filters.status ?? ""}>
            <option value="">{t("anyStatus")}</option>
            {ACCOUNT_STATUSES.map((s) => (
              <option key={s} value={s}>
                {t(`statuses.${s}`)}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("admin")}</span>
          <Select name="admin" defaultValue={admin}>
            <option value="">{t("either")}</option>
            <option value="yes">{t("onlyAdmins")}</option>
            <option value="no">{t("notAdmins")}</option>
          </Select>
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("workspace")}</span>
          <Select name="workspace" defaultValue={workspace}>
            <option value="">{t("anyWorkspace")}</option>
            <option value="some">{t("onSome")}</option>
            <option value="none">{t("onNone")}</option>
          </Select>
        </label>
        <button type="submit" className={buttonStyles({})}>
          {t("filter")}
        </button>
      </form>

      <div className="mt-6">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <AccountList
            initial={got.data}
            filters={filters}
            search={searchAccounts}
            pager={<Pager className="mt-4" path={`/${locale}/app/admin/accounts`} params={kept} nextCursor={got.data.page.next_cursor} />}
          />
        )}
      </div>
    </div>
  );
}
