"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState, useTransition, type FormEvent, type ReactNode } from "react";

import { Button } from "@/components/app/button";
import { Input } from "@/components/app/field";
import { EmptyState } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import type { AccountFilters } from "@/lib/admin/admin";
import type { ActionResult } from "@/lib/actions/result";
import type { components } from "@/lib/api/schema.gen";

type Account = components["schemas"]["AdminAccount"];
type Page = components["schemas"]["AdminAccountPage"];
type Search = (locale: string, input: unknown) => Promise<ActionResult<Page>>;

/**
 * The account list (decision 0078): the page the server loaded with the
 * URL's filters, or, once a search is made, what it found. The search text
 * goes to the server in an action, never in the URL.
 */
export function AccountList({ initial, filters, search, pager }: { initial: Page; filters: AccountFilters; search: Search; pager: ReactNode }) {
  const t = useTranslations("App.admin.accounts");
  const locale = useLocale();
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<{ query: string; rows: Account[]; next: string | null } | null>(null);
  const [failed, setFailed] = useState(false);
  const [pending, start] = useTransition();

  const run = (q: string, cursor?: string) =>
    start(async () => {
      // The list's own cursor is not the search's.
      const got = await search(locale, { query: q, status: filters.status, platform_admin: filters.platform_admin, no_workspace: filters.no_workspace, cursor });
      if (!got.ok) {
        setFailed(true);
        return;
      }
      setFailed(false);
      setFound((prev) => ({
        query: q,
        rows: cursor && prev ? [...prev.rows, ...got.data.data] : got.data.data,
        next: got.data.page.next_cursor ?? null,
      }));
    });

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const q = query.trim();
    if (!q) {
      setFound(null);
      return;
    }
    run(q);
  };

  const rows = found ? found.rows : initial.data;

  return (
    <div>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-3 text-[13.5px]" role="search">
        <label className="flex w-full flex-col gap-1 sm:w-72">
          <span className="text-muted">{t("search")}</span>
          <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={100} placeholder={t("searchPlaceholder")} />
        </label>
        <Button type="submit" variant="secondary" pending={pending}>
          {t("searchButton")}
        </Button>
        {found && (
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              setQuery("");
              setFound(null);
              setFailed(false);
            }}
          >
            {t("clearSearch")}
          </Button>
        )}
      </form>
      <p className="mt-1.5 text-[12.5px] text-muted">{t("searchNote")}</p>
      {failed && (
        <p role="alert" className="mt-3 rounded-lg bg-panel px-3 py-2.5 text-[13.5px]">
          {t("searchError")}
        </p>
      )}

      <div className="mt-5">
        {rows.length === 0 ? <EmptyState title={t("none")} body={t("noneBody")} /> : <AccountTable rows={rows} />}
        {found ? (
          found.next && (
            <Button className="mt-4" variant="secondary" pending={pending} onClick={() => run(found.query, found.next!)}>
              {t("more")}
            </Button>
          )
        ) : (
          pager
        )}
      </div>
    </div>
  );
}

function AccountTable({ rows }: { rows: Account[] }) {
  const t = useTranslations("App.admin.accounts");
  const format = useFormatter();
  return (
    <div className="overflow-x-auto rounded-[20px] bg-white ring-1 ring-line">
      <table className="w-full min-w-[640px] text-left text-[13.5px]">
        <thead className="text-[12px] text-muted">
          <tr className="border-b border-line">
            <th className="px-5 py-3 font-medium">{t("columns.name")}</th>
            <th className="px-3 py-3 font-medium">{t("columns.status")}</th>
            <th className="px-3 py-3 font-medium">{t("columns.workspaces")}</th>
            <th className="px-5 py-3 font-medium">{t("columns.created")}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {rows.map((a) => (
            <tr key={a.id}>
              <td className="max-w-[22rem] px-5 py-3">
                <Link href={`/app/admin/accounts/${a.id}`} className="font-medium break-words hover:underline">
                  {accountName(a, t)}
                </Link>
                {a.platform_admin && <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[12px] text-muted">{t("adminBadge")}</span>}
                <span className="block text-[12.5px] break-words text-muted">{a.email || t("noEmail")}</span>
              </td>
              <td className="px-3 py-3">
                <StatusBadge status={a.status} />
              </td>
              <td className="px-3 py-3 tabular-nums">{t("workspaces", { count: a.workspaces })}</td>
              <td className="px-5 py-3 text-muted tabular-nums">{format.dateTime(new Date(a.created_at), { dateStyle: "medium", timeZone: "America/Toronto" })}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** How the panel names an account: its name, or why it has none. */
export function accountName(a: Pick<Account, "display_name" | "status">, t: (key: "closedName" | "noName") => string): string {
  if (a.status === "closed") return t("closedName");
  return a.display_name || t("noName");
}

export function StatusBadge({ status }: { status: Account["status"] }) {
  const t = useTranslations("App.admin.accounts.statuses");
  const tone = { active: "text-muted", locked: "bg-warning/15 font-medium", closed: "bg-panel font-medium" }[status];
  return <span className={`rounded-full px-2 py-0.5 text-[12px] ${tone}`}>{t(status)}</span>;
}
