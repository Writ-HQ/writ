import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { JobActions } from "@/components/admin/job-actions";
import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, JOB_STATES, canCancelJob, canRetryJob, jobStateParam } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { cancelJob, retryJob } from "./actions";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("jobs")} | Writ` };
}

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

// Background jobs (decision 0079): failed and retrying ones unless the URL
// names a state, newest first, a page at a time. Kind, workspace, attempts
// and times only: never a job's arguments or errors. A failed job can be
// run again and a waiting one cancelled, each with one click.
export default async function AdminJobsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.jobs");
  const ts = await getTranslations("App.admin.system.jobs.states");
  const sp = await searchParams;
  const state = jobStateParam(sp);
  const after = one(sp.after);
  const got = await callApi(() =>
    api.GET("/v1/admin/jobs", { params: { query: { limit: LIST_PAGE, ...(state ? { state } : {}), ...(after ? { cursor: after } : {}) } } }),
  );
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const kept = new URLSearchParams();
  if (state) kept.set("state", state);
  if (after) kept.set("after", after);
  const filters: { key: string; label: string; href: string; on: boolean }[] = [
    { key: "problems", label: t("problems"), href: "/app/admin/jobs", on: !state },
    ...JOB_STATES.filter((s) => s !== "completed" && s !== "pending").map((s) => ({ key: s, label: ts(s), href: `/app/admin/jobs?state=${s}`, on: state === s })),
  ];

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <nav aria-label={t("filter")} className="mt-4 flex flex-wrap gap-2">
        {filters.map((f) => (
          <Link
            key={f.key}
            href={f.href}
            aria-current={f.on ? "page" : undefined}
            className={`press rounded-full px-3 py-1 text-[14.5px] ring-1 ${f.on ? "bg-ink text-white ring-ink" : "bg-white ring-line hover:bg-panel"}`}
          >
            {f.label}
          </Link>
        ))}
      </nav>
      <div className="mt-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={state ? t("noneInState") : t("noneBody")} />
        ) : (
          <div className="overflow-x-auto rounded-[20px] bg-white ring-1 ring-line">
            <table className="w-full min-w-[760px] text-left text-[15px]">
              <thead className="text-[13.5px] text-muted">
                <tr className="border-b border-line">
                  <th className="px-5 py-3 font-medium">{t("columns.job")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.workspace")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.state")}</th>
                  <th className="px-3 py-3 font-medium">{t("columns.when")}</th>
                  <th className="px-5 py-3 font-medium">
                    <span className="sr-only">{t("columns.actions")}</span>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {got.data.data.map((j) => {
                  const at = j.finalized_at ?? j.attempted_at ?? j.scheduled_at;
                  return (
                    <tr key={j.id}>
                      <td className="px-5 py-3">
                        <code className="text-[14px]">{j.kind}</code>
                        <span className="block text-[14px] text-muted tabular-nums">{t("id", { id: j.id })}</span>
                      </td>
                      <td className="max-w-[16rem] px-3 py-3 break-words">
                        {j.workspace ? (
                          <Link href={`/app/admin/workspaces/${j.workspace.id}`} className="hover:underline">
                            {j.workspace.name}
                          </Link>
                        ) : (
                          <span className="text-muted">{t("noWorkspace")}</span>
                        )}
                      </td>
                      <td className="px-3 py-3">
                        <span className={j.state === "failed" ? "font-medium text-red-700" : ""}>{ts(j.state)}</span>
                        <span className="block text-[14px] text-muted tabular-nums">{t("attempts", { attempt: j.attempt, max: j.max_attempts })}</span>
                      </td>
                      <td className="px-3 py-3 text-muted tabular-nums">
                        <time dateTime={at}>{when(at)}</time>
                        <span className="block text-[14px]">{t(j.finalized_at ? "finished" : j.attempted_at ? "lastTried" : "due")}</span>
                      </td>
                      <td className="px-5 py-3 text-right">
                        <JobActions id={j.id} kind={j.kind} retry={canRetryJob(j.state) ? retryJob : undefined} cancel={canCancelJob(j.state) ? cancelJob : undefined} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        {got.ok && <Pager className="mt-4" path={`/${locale}/app/admin/jobs`} params={kept} nextCursor={got.data.page.next_cursor} />}
      </div>
    </div>
  );
}
