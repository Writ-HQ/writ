import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { WorkspaceSuspension } from "@/components/admin/workspace-suspension";
import { EmptyState, LoadError } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { changeSuspension } from "./actions";

type Props = { params: Promise<{ locale: string; id: string }> };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("workspaces")} — Writ` };
}

// One workspace as the admin panel sees it (decision 0076): what it is,
// its plan, its owners and team by role, counts of its people and of what
// it sent in the last 30 days, and suspending it. Never what is inside.
export default async function AdminWorkspacePage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.workspaces");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const tb = await getTranslations("App.billing.status");
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const n = (v: number) => format.number(v);

  const back = (
    <Link href="/app/admin/workspaces" className="text-[13px] font-medium text-accent hover:underline">
      ← {t("back")}
    </Link>
  );
  if (!UUID.test(id)) return <EmptyState title={t("notFoundTitle")} body={t("notFoundBody")} />;
  const got = await callApi(() => api.GET("/v1/admin/workspaces/{workspace_id}", { params: { path: { workspace_id: id } } }));
  if (!got.ok && got.status === 404) {
    return (
      <div className="flex flex-col items-start gap-4">
        {back}
        <EmptyState title={t("notFoundTitle")} body={t("notFoundBody")} />
      </div>
    );
  }
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const d = got.data;
  const w = d.workspace;

  return (
    <div className="flex flex-col gap-5">
      <div>
        {back}
        <h2 className="mt-3 text-[20px] font-semibold tracking-[-0.01em]">{w.name}</h2>
        <p className="mt-1 text-[13.5px] text-muted">
          {tk(w.kind)} · {tb(w.billing.status)}
          {w.billing.suspended_at && <span className="ml-2 rounded-full bg-warning/15 px-2 py-0.5 text-[12px] font-medium text-ink">{t("suspended")}</span>}
        </p>
      </div>

      <div className="grid gap-5 lg:grid-cols-2">
        <Card title={t("facts")}>
          <Facts>
            <Fact label={t("slug")}>{w.slug}</Fact>
            <Fact label={t("created")}>{when(w.created_at)}</Fact>
            <Fact label={t("timeZone")}>{d.time_zone}</Fact>
            {w.billing.trial_ends_at && <Fact label={t("trialEnds")}>{when(w.billing.trial_ends_at)}</Fact>}
            {w.billing.grace_ends_at && <Fact label={t("graceEnds")}>{when(w.billing.grace_ends_at)}</Fact>}
            {w.billing.suspended_at && <Fact label={t("suspendedSince")}>{when(w.billing.suspended_at)}</Fact>}
          </Facts>
        </Card>

        <Card title={t("team")} hint={t("members", { count: w.members })}>
          <Facts>
            {(["owner", "admin", "staff", "volunteer"] as const).map((r) => (
              <Fact key={r} label={t(`roles.${r}`)}>
                {n(d.roles[r])}
              </Fact>
            ))}
          </Facts>
          <h3 className="mt-4 text-[12px] font-medium text-muted">{t("owners")}</h3>
          {d.owners.length === 0 ? (
            <p className="mt-1 text-[13.5px]">{t("noOwners")}</p>
          ) : (
            <ul className="mt-1 flex flex-col gap-1 text-[13.5px]">
              {d.owners.map((o) => (
                <li key={o.id} className="min-w-0 break-words">
                  <span className="font-medium">{o.display_name || o.email || o.id}</span>{" "}
                  <span className="text-muted">{o.email || t("noEmail")}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card title={t("use")} hint={t("useNote")}>
          <Facts>
            <Fact label={t("people")}>{n(d.people)}</Fact>
            <Fact label={t("mailings")}>{n(d.mailings_last_30_days)}</Fact>
            <Fact label={t("emails")}>{n(d.emails_last_30_days)}</Fact>
          </Facts>
        </Card>

        <Card title={t("suspendTitle")}>
          <WorkspaceSuspension id={w.id} name={w.name} suspended={Boolean(w.billing.suspended_at)} change={changeSuspension} />
        </Card>
      </div>
    </div>
  );
}

function Facts({ children }: { children: ReactNode }) {
  return <dl className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 text-[13.5px]">{children}</dl>;
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted">{label}</dt>
      <dd className="text-right font-medium tabular-nums">{children}</dd>
    </>
  );
}
