import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError } from "@/components/app/states";
import { Card, CardLink } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, BOUNCE_LIMIT, COMPLAINT_LIMIT, PURGE_COUNTS, providerModeKey, purgeRemoved, rateLevel } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import type { components } from "@/lib/api/schema.gen";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };
type Counts = components["schemas"]["AdminEmailCounts"];

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("system")} — Writ` };
}

const tone = { ok: "", near: "text-amber-700", over: "font-semibold text-red-700" } as const;

// How Writ is running (decision 0078): whether the database, Redis and the
// worker answer, how each provider is set up, background jobs, email
// bounces and complaints, and the retention purge. Counts and words only:
// never a job's arguments or errors, never a key or an address.
export default async function AdminSystemPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.system");
  const got = await callApi(() => api.GET("/v1/admin/system"));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const s = got.data;
  const format = await getFormatter();
  const n = (v: number) => format.number(v);
  const pct = (count: number, sent: number) => (sent === 0 ? "—" : format.number(count / sent, { style: "percent", maximumFractionDigits: 2 }));
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const mode = (m: string) => {
    const key = providerModeKey(m);
    return key ? t(`modes.${key}` as Parameters<typeof t>[0]) : m;
  };
  const failed = s.jobs.by_state.find((x) => x.state === "failed");
  const retrying = s.jobs.by_state.find((x) => x.state === "retrying");

  const emailRow = (label: string, c: Counts) => (
    <tr key={label}>
      <th scope="row" className="py-2 pr-4 text-left font-medium">
        {label}
      </th>
      <td className="px-3 py-2 tabular-nums">{n(c.sent)}</td>
      <td className={`px-3 py-2 tabular-nums ${tone[rateLevel(c.bounced, c.sent, BOUNCE_LIMIT)]}`}>
        {n(c.bounced)} ({pct(c.bounced, c.sent)})
      </td>
      <td className={`px-3 py-2 tabular-nums ${tone[rateLevel(c.complained, c.sent, COMPLAINT_LIMIT)]}`}>
        {n(c.complained)} ({pct(c.complained, c.sent)})
      </td>
    </tr>
  );

  return (
    <div className="flex flex-col gap-5">
      <Card title={t("checks.title")} hint={t("checks.hint")}>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Check label={t("checks.database")} good={s.checks.database === "ok"} text={t(`checks.states.${s.checks.database}`)} />
          <Check label={t("checks.redis")} good={s.checks.redis !== "failed"} text={t(`checks.states.${s.checks.redis}`)} />
          <Check
            label={t("checks.worker")}
            good={s.checks.worker === "running"}
            text={t(`checks.states.${s.checks.worker}`)}
            note={s.worker_started_at ? t("checks.workerStarted", { date: when(s.worker_started_at) }) : t("checks.workerNever")}
          />
        </dl>
      </Card>

      <Card title={t("providers.title")} hint={t("providers.hint")}>
        <table className="w-full text-left text-[13.5px]">
          <thead className="text-[12px] text-muted">
            <tr className="border-b border-line">
              <th className="py-2 pr-4 font-medium">{t("providers.name")}</th>
              <th className="px-3 py-2 font-medium">{t("providers.source")}</th>
              <th className="py-2 pl-3 font-medium">{t("providers.mode")}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {s.providers.map((p) => (
              <tr key={`${p.source}-${p.name}`}>
                <td className="py-2 pr-4">{t(`providers.names.${p.name}`)}</td>
                <td className="px-3 py-2 text-muted">{t(`providers.sources.${p.source}`)}</td>
                <td className={`py-2 pl-3 ${p.mode === "off" ? "text-muted" : ""}`}>{mode(p.mode)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {s.worker_started_at === null && <p className="mt-3 text-[13px] text-muted">{t("providers.noWorker")}</p>}
      </Card>

      <Card
        title={t("jobs.title")}
        hint={t("jobs.hint")}
        action={<CardLink href="/app/admin/jobs">{t("jobs.list", { count: (failed?.count ?? 0) + (retrying?.count ?? 0) })}</CardLink>}
      >
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          {s.jobs.by_state
            .filter((x) => x.state !== "pending" || x.count > 0)
            .map((x) => (
              <div key={x.state}>
                <dt className="text-[13px] leading-snug text-muted">{t(`jobs.states.${x.state}`)}</dt>
                <dd className={`mt-1 text-[22px] font-semibold tabular-nums ${x.state === "failed" && x.last_day > 0 ? "text-amber-700" : ""}`}>{n(x.count)}</dd>
                {(x.state === "failed" || x.state === "cancelled" || x.state === "completed") && (
                  <dd className="text-[12.5px] text-muted">{t("jobs.lastDay", { count: x.last_day })}</dd>
                )}
              </div>
            ))}
        </dl>
        {s.jobs.by_kind.length > 0 && (
          <div className="mt-5 overflow-x-auto">
            <table className="w-full min-w-[560px] text-left text-[13.5px]">
              <thead className="text-[12px] text-muted">
                <tr className="border-b border-line">
                  <th className="py-2 pr-4 font-medium">{t("jobs.kind")}</th>
                  <th className="px-3 py-2 font-medium">{t("jobs.waiting")}</th>
                  <th className="px-3 py-2 font-medium">{t("jobs.completed")}</th>
                  <th className="py-2 pl-3 font-medium">{t("jobs.failed")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {s.jobs.by_kind.map((k) => (
                  <tr key={k.kind}>
                    <td className="py-2 pr-4">
                      <code className="text-[12.5px]">{k.kind}</code>
                    </td>
                    <td className="px-3 py-2 tabular-nums">{n(k.waiting)}</td>
                    <td className="px-3 py-2 tabular-nums">{t("jobs.dayWeek", { day: k.completed_day, week: k.completed_week })}</td>
                    <td className={`py-2 pl-3 tabular-nums ${k.failed_day > 0 ? "text-amber-700" : ""}`}>{t("jobs.dayWeek", { day: k.failed_day, week: k.failed_week })}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Card title={t("email.title")} hint={t("email.hint", { bounces: format.number(BOUNCE_LIMIT, { style: "percent" }), complaints: format.number(COMPLAINT_LIMIT, { style: "percent", maximumFractionDigits: 1 }) })}>
        <table className="w-full text-left text-[13.5px]">
          <thead className="text-[12px] text-muted">
            <tr className="border-b border-line">
              <th className="py-2 pr-4 font-medium">
                <span className="sr-only">{t("email.period")}</span>
              </th>
              <th className="px-3 py-2 font-medium">{t("email.sent")}</th>
              <th className="px-3 py-2 font-medium">{t("email.bounced")}</th>
              <th className="px-3 py-2 font-medium">{t("email.complained")}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {emailRow(t("email.week"), s.email.week)}
            {emailRow(t("email.month"), s.email.month)}
          </tbody>
        </table>
        <h3 className="mt-5 text-[13.5px] font-semibold">{t("email.nearest")}</h3>
        {s.email.workspaces.length === 0 ? (
          <p className="mt-2 text-[13px] text-muted">{t("email.noneNear")}</p>
        ) : (
          <table className="mt-2 w-full text-left text-[13.5px]">
            <tbody className="divide-y divide-line">
              {s.email.workspaces.map((w) => (
                <tr key={w.workspace.id}>
                  <th scope="row" className="py-2 pr-4 text-left font-medium">
                    <Link href={`/app/admin/workspaces/${w.workspace.id}`} className="hover:underline">
                      {w.workspace.name}
                    </Link>
                  </th>
                  <td className="px-3 py-2 tabular-nums">{n(w.month.sent)}</td>
                  <td className={`px-3 py-2 tabular-nums ${tone[rateLevel(w.month.bounced, w.month.sent, BOUNCE_LIMIT)]}`}>
                    {n(w.month.bounced)} ({pct(w.month.bounced, w.month.sent)})
                  </td>
                  <td className={`px-3 py-2 tabular-nums ${tone[rateLevel(w.month.complained, w.month.sent, COMPLAINT_LIMIT)]}`}>
                    {n(w.month.complained)} ({pct(w.month.complained, w.month.sent)})
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>

      <Card title={t("purge.title")} hint={t("purge.hint")}>
        <p className={`text-[13.5px] ${s.purge.overdue ? "font-semibold text-amber-700" : ""}`} role={s.purge.overdue ? "status" : undefined}>
          {s.purge.last_succeeded_at
            ? t(s.purge.overdue ? "purge.overdue" : "purge.last", { date: when(s.purge.last_succeeded_at) })
            : t("purge.never")}
        </p>
        {s.purge.runs.length > 0 && (
          <ol className="mt-4 divide-y divide-line text-[13.5px]">
            {s.purge.runs.map((r) => (
              <li key={r.id} className="py-2">
                <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
                  <time dateTime={r.started_at} className="w-48 shrink-0 text-muted tabular-nums">
                    {when(r.started_at)}
                  </time>
                  <span className={r.outcome === "failed" ? "font-medium text-red-700" : ""}>{t(`purge.outcomes.${r.outcome}`)}</span>
                  {r.outcome !== "running" && <span className="text-muted">{t("purge.removed", { count: purgeRemoved(r.counts), workspaces: r.counts.tenants ?? 0 })}</span>}
                </div>
                {purgeRemoved(r.counts) > 0 && (
                  <p className="mt-1 text-[12.5px] text-muted">
                    {PURGE_COUNTS.filter((k) => k !== "tenants" && (r.counts[k] ?? 0) > 0)
                      .map((k) => `${t(`purge.counts.${k}`)} ${n(r.counts[k] ?? 0)}`)
                      .join(" · ")}
                  </p>
                )}
              </li>
            ))}
          </ol>
        )}
      </Card>
    </div>
  );
}

function Check({ label, good, text, note }: { label: string; good: boolean; text: string; note?: string }) {
  return (
    <div>
      <dt className="text-[13px] leading-snug text-muted">{label}</dt>
      <dd className={`mt-1 flex items-center gap-2 text-[15px] font-semibold ${good ? "" : "text-red-700"}`}>
        <span aria-hidden className={`size-2 rounded-full ${good ? "bg-emerald-600" : "bg-red-600"}`} />
        {text}
      </dd>
      {note && <dd className="mt-0.5 text-[12.5px] text-muted">{note}</dd>}
    </div>
  );
}
