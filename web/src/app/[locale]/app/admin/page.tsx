import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { LoadError } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin");
  return { title: `${t("title")} | Writ` };
}

// The admin panel's overview (decision 0076): counts across Writ, never
// what is inside a workspace.
export default async function AdminOverviewPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.overview");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const tb = await getTranslations("App.billing.status");
  const got = await callApi(() => api.GET("/v1/admin/overview"));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const o = got.data;
  const format = await getFormatter();
  const n = (v: number) => format.number(v);

  return (
    <div className="flex flex-col gap-5">
      <Card title={t("attention")}>
        <dl className="grid gap-4 sm:grid-cols-2">
          <Stat label={t("inReview")} value={n(o.mailings_in_review)} warn={o.mailings_in_review > 0}>
            {o.mailings_in_review > 0 && (
              <Link href="/app/admin/reviews" className="text-[14.5px] underline underline-offset-2">
                {t("review")}
              </Link>
            )}
          </Stat>
          <Stat label={t("failedJobs")} value={n(o.failed_jobs)} warn={o.failed_jobs > 0}>
            {o.failed_jobs > 0 && (
              <Link href="/app/admin/jobs" className="text-[14.5px] underline underline-offset-2">
                {t("seeJobs")}
              </Link>
            )}
          </Stat>
          <Stat label={t("newErrors")} value={n(o.errors.new_today)} warn={o.errors.new_today > 0}>
            {o.errors.new_today > 0 && (
              <Link href="/app/admin/errors" className="text-[14.5px] underline underline-offset-2">
                {t("seeErrors")}
              </Link>
            )}
          </Stat>
          <Stat label={t("openErrors")} value={n(o.errors.open)} />
        </dl>
      </Card>

      <Card title={t("workspaces")}>
        <dl className="grid gap-4 sm:grid-cols-3">
          <Stat label={t("total")} value={n(o.workspaces.total)} />
          <Stat label={t("createdThisWeek")} value={n(o.workspaces.created_this_week)} />
          <Stat label={t("trialsEnding")} value={n(o.workspaces.trials_ending_this_week)} />
        </dl>
      </Card>

      <div className="grid gap-5 lg:grid-cols-2">
        <Card title={t("byKind")}>
          <Breakdown rows={o.workspaces.by_kind.map((k) => ({ key: k.kind, label: tk(k.kind), value: n(k.count) }))} />
        </Card>
        <Card title={t("byStatus")}>
          <Breakdown rows={o.workspaces.by_billing_status.map((s) => ({ key: s.status, label: tb(s.status), value: n(s.count) }))} />
        </Card>
      </div>

      <Card title={t("accounts")}>
        <dl className="grid gap-4 sm:grid-cols-4">
          <Stat label={t("total")} value={n(o.accounts.total)} />
          <Stat label={t("createdThisWeek")} value={n(o.accounts.created_this_week)} />
          <Stat label={t("locked")} value={n(o.accounts.locked)} />
          <Stat label={t("admins")} value={n(o.accounts.platform_admins)} />
        </dl>
      </Card>
    </div>
  );
}

function Stat({ label, value, warn = false, children }: { label: string; value: string; warn?: boolean; children?: ReactNode }) {
  return (
    <div>
      <dt className="text-[14.5px] leading-snug text-muted">{label}</dt>
      <dd className={`mt-1 text-[24px] font-semibold tabular-nums ${warn ? "text-amber-700" : ""}`}>{value}</dd>
      {children}
    </div>
  );
}

function Breakdown({ rows }: { rows: { key: string; label: string; value: string }[] }) {
  return (
    <ul className="divide-y divide-line text-[15px]">
      {rows.map((r) => (
        <li key={r.key} className="flex justify-between gap-4 py-2">
          <span>{r.label}</span>
          <span className="tabular-nums">{r.value}</span>
        </li>
      ))}
    </ul>
  );
}
