import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError } from "@/components/app/states";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, adminActionKey } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("activity")} | Writ` };
}

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

// What Writ's platform admins did (decision 0076), newest first, a page at
// a time; the cursor rides in the URL and holds an id only. Times are on
// Toronto's clock, said so, as admins work across Canada's time zones.
export default async function AdminActivityPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.activity");
  const after = one((await searchParams).after);
  const got = await callApi(() => api.GET("/v1/admin/activity", { params: { query: { limit: LIST_PAGE, ...(after ? { cursor: after } : {}) } } }));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const kept = new URLSearchParams();
  if (after) kept.set("after", after);

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <div className="mt-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <ol className="divide-y divide-line rounded-[20px] bg-white text-[15px] ring-1 ring-line">
            {got.data.data.map((a) => {
              const key = adminActionKey(a.action);
              const target = a.target_user ? `${a.target_user.display_name || a.target_user.email || t("anAccount")}${a.target_user.email ? ` (${a.target_user.email})` : ""}` : t("anAccount");
              const workspace = a.workspace?.name || t("aWorkspace");
              const job = typeof a.metadata.kind === "string" ? a.metadata.kind : "";
              const error = typeof a.metadata.type === "string" ? a.metadata.type : "";
              return (
                <li key={a.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3">
                  <time dateTime={a.created_at} className="w-48 shrink-0 text-muted tabular-nums">
                    {when(a.created_at)}
                  </time>
                  <span className="min-w-0 flex-1">
                    <span className="font-medium">{a.actor.display_name || a.actor.email || t("someone")}</span>{" "}
                    {key ? t(`actions.${key}` as Parameters<typeof t>[0], { target, workspace, job, error }) : <code className="text-[14px]">{a.action}</code>}
                    {a.reason && <span className="mt-0.5 block text-[14.5px] text-muted">{t("reason", { reason: a.reason })}</span>}
                  </span>
                </li>
              );
            })}
          </ol>
        )}
        {got.ok && <Pager className="mt-4" path={`/${locale}/app/admin/activity`} params={kept} nextCursor={got.data.page.next_cursor} />}
      </div>
    </div>
  );
}
