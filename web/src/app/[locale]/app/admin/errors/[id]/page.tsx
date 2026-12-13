import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { ErrorActions } from "@/components/admin/error-actions";
import { EmptyState, LoadError } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, errorChanges, errorWhere } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { changeError } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("errors")} — Writ` };
}

// One error (decision 0080): its type, where it happened, how often, the
// stack of its latest occurrence, and its latest occurrences with the
// workspace and account they happened for. Never its message or what was
// asked. Resolving, ignoring and reopening are recorded in the activity.
export default async function AdminErrorPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.errors");
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);

  const back = (
    <Link href="/app/admin/errors" className="text-[14px] font-medium text-accent hover:underline">
      ← {t("back")}
    </Link>
  );
  const missing = (
    <div className="flex flex-col items-start gap-4">
      {back}
      <EmptyState title={t("notFoundTitle")} body={t("notFoundBody")} />
    </div>
  );
  if (!UUID.test(id)) return missing;
  const got = await callApi(() => api.GET("/v1/admin/errors/{error_id}", { params: { path: { error_id: id } } }));
  if (!got.ok && got.status === 404) return missing;
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const { error: e, events } = got.data;
  const latest = events[0];

  return (
    <div className="flex flex-col gap-5">
      <div>
        {back}
        <h2 className="mt-3 text-[20px] font-semibold tracking-[-0.01em] break-words">
          <code>{e.type}</code>
        </h2>
        <p className="mt-1 flex flex-wrap items-center gap-2 text-[14.5px] text-muted">
          {e.summary && <span>{e.summary}</span>}
          <span className={`rounded-full px-2 py-0.5 text-[13px] ${e.status === "open" ? "bg-red-50 text-red-700" : "bg-panel"}`}>{t(`statuses.${e.status}`)}</span>
          {e.level === "panic" && <span className="rounded-full bg-red-50 px-2 py-0.5 text-[13px] text-red-700">{t("panic")}</span>}
        </p>
        <div className="mt-4">
          <ErrorActions id={e.id} changes={errorChanges(e.status)} action={changeError} />
        </div>
      </div>

      <Card title={t("facts")}>
        <dl className="grid gap-x-6 gap-y-3 text-[14.5px] sm:grid-cols-2">
          <Fact label={t("columns.service")}>{t(`services.${e.service}`)}</Fact>
          <Fact label={e.job_kind ? t("jobKind") : t("route")}>
            <code className="text-[13.5px] break-all">{errorWhere(e) || t("nowhere")}</code>
          </Fact>
          <Fact label={t("columns.occurrences")}>
            {t("counts", { all: format.number(e.occurrences), day: format.number(e.last_day), week: format.number(e.last_week) })}
          </Fact>
          <Fact label={t("seen")}>
            {t("seenRange", { first: when(e.first_seen_at), last: when(e.last_seen_at) })}
          </Fact>
        </dl>
      </Card>

      <Card title={t("stack")}>
        {!latest || latest.frames.length === 0 ? (
          <p className="text-[14.5px] text-muted">{t("noStack")}</p>
        ) : (
          <>
            <p className="mb-3 text-[14px] text-muted">{t("stackHelp")}</p>
            <ol className="divide-y divide-line overflow-x-auto rounded-xl ring-1 ring-line">
              {[...latest.frames].reverse().map((f, i) => (
                <li key={i} className={`px-4 py-2 font-mono text-[13.5px] ${f.in_app ? "" : "text-muted"}`}>
                  <span className={f.in_app ? "font-semibold" : ""}>{f.function || t("unknownFunction")}</span>
                  <span className="block break-all">
                    {f.file}
                    {f.line > 0 && `:${f.line}`}
                  </span>
                </li>
              ))}
            </ol>
          </>
        )}
      </Card>

      <Card title={t("occurrences")}>
        {events.length === 0 ? (
          <p className="text-[14.5px] text-muted">{t("noOccurrences")}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[720px] text-left text-[14.5px]">
              <thead className="text-[13px] text-muted">
                <tr className="border-b border-line">
                  <th className="py-2 pr-3 font-medium">{t("columns.when")}</th>
                  <th className="px-3 py-2 font-medium">{t("columns.workspace")}</th>
                  <th className="px-3 py-2 font-medium">{t("columns.account")}</th>
                  <th className="px-3 py-2 font-medium">{t("columns.request")}</th>
                  <th className="py-2 pl-3 font-medium">{t("columns.release")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {events.map((ev) => (
                  <tr key={ev.id}>
                    <td className="py-2 pr-3 text-muted tabular-nums">
                      <time dateTime={ev.occurred_at}>{when(ev.occurred_at)}</time>
                    </td>
                    <td className="max-w-[14rem] px-3 py-2 break-words">
                      {ev.workspace ? (
                        <Link href={`/app/admin/workspaces/${ev.workspace.id}`} className="hover:underline">
                          {ev.workspace.name}
                        </Link>
                      ) : (
                        <span className="text-muted">{t("noValue")}</span>
                      )}
                    </td>
                    <td className="max-w-[14rem] px-3 py-2 break-words">
                      {ev.account ? (
                        <Link href={`/app/admin/accounts/${ev.account.id}`} className="hover:underline">
                          {ev.account.display_name || ev.account.email || t("anAccount")}
                        </Link>
                      ) : (
                        <span className="text-muted">{t("noValue")}</span>
                      )}
                    </td>
                    <td className="px-3 py-2">
                      {ev.status_code != null && <span className="tabular-nums">{ev.status_code} </span>}
                      {ev.request_id && <code className="text-[13px] text-muted break-all">{ev.request_id}</code>}
                      {ev.status_code == null && !ev.request_id && <span className="text-muted">{t("noValue")}</span>}
                    </td>
                    <td className="py-2 pl-3">
                      <code className="text-[13px] break-all">{ev.release || "—"}</code>
                      {ev.environment && <span className="block text-[13px] text-muted">{ev.environment}</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p className="mt-3 text-[13.5px] text-muted">{t("occurrencesHelp")}</p>
          </div>
        )}
      </Card>
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-[13.5px] text-muted">{label}</dt>
      <dd className="mt-0.5">{children}</dd>
    </div>
  );
}
