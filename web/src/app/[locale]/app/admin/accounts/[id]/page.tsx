import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { AccountChange } from "@/components/admin/account-change";
import { StatusBadge, accountName } from "@/components/admin/account-list";
import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, eventKey } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { changeAccount } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("accounts")} — Writ` };
}

// One account as the admin panel sees it (decision 0077): who, the
// workspaces it is on with its role, the types and times of its security
// events, locking, closing and its access report. Never what is inside a
// workspace.
export default async function AdminAccountPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.accounts");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);

  const back = (
    <Link href="/app/admin/accounts" className="text-[13px] font-medium text-accent hover:underline">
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
  const [got, me] = await Promise.all([
    callApi(() => api.GET("/v1/admin/accounts/{account_id}", { params: { path: { account_id: id } } })),
    callApi(() => api.GET("/v1/me")),
  ]);
  if (!got.ok && got.status === 404) return missing;
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const { account: a, workspaces, events } = got.data;
  const name = accountName(a, t);
  const self = me.ok && me.data.id === a.id;
  const soleOwner = workspaces.some((w) => w.sole_owner);
  const has = (key: string) => t.has(`eventTypes.${key}` as "eventTypes.user__provisioned");

  return (
    <div className="flex flex-col gap-5">
      <div>
        {back}
        <h2 className="mt-3 text-[20px] font-semibold tracking-[-0.01em] break-words">{name}</h2>
        <p className="mt-1 flex flex-wrap items-center gap-2 text-[13.5px] text-muted">
          <span className="break-words">{a.email || t("noEmail")}</span>
          <StatusBadge status={a.status} />
          {a.platform_admin && <span className="rounded-full bg-panel px-2 py-0.5 text-[12px]">{t("adminBadge")}</span>}
          {self && <span className="rounded-full bg-panel px-2 py-0.5 text-[12px]">{t("self")}</span>}
        </p>
      </div>

      <div className="grid gap-5 lg:grid-cols-2">
        <Card title={t("facts")}>
          <Facts>
            <Fact label={t("language")}>{t(`languages.${a.locale}`)}</Fact>
            <Fact label={t("created")}>{when(a.created_at)}</Fact>
            {a.locked_at && a.status === "locked" && <Fact label={t("lockedSince")}>{when(a.locked_at)}</Fact>}
            {a.closed_at && <Fact label={t("closedSince")}>{when(a.closed_at)}</Fact>}
          </Facts>
        </Card>

        <Card title={t("memberships")} hint={t("membershipsNote")}>
          {workspaces.length === 0 ? (
            <p className="text-[13.5px] text-muted">{t("noMemberships")}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-line text-[13.5px]">
              {workspaces.map((w) => (
                <li key={w.workspace.id} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0">
                  <span className="min-w-0 break-words">
                    <Link href={`/app/admin/workspaces/${w.workspace.id}`} className="font-medium hover:underline">
                      {w.workspace.name}
                    </Link>{" "}
                    <span className="text-muted">{tk(w.workspace.kind)}</span>
                  </span>
                  <span className="flex items-center gap-2 text-muted">
                    {t(`roles.${w.role}`)}
                    {w.status !== "active" && <span>· {t(`memberStatus.${w.status}`)}</span>}
                    {w.sole_owner && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[12px] font-medium text-ink">{t("soleOwner")}</span>}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card title={t("events")} hint={t("eventsNote")}>
          {events.length === 0 ? (
            <p className="text-[13.5px] text-muted">{t("noEvents")}</p>
          ) : (
            <ul className="flex flex-col gap-1.5 text-[13.5px]">
              {events.map((e) => {
                const key = eventKey(e.type, has);
                return (
                  <li key={e.id} className="flex flex-wrap justify-between gap-x-3">
                    <span>{key ? t(`eventTypes.${key}` as "eventTypes.user__provisioned") : e.type}</span>
                    <span className="text-muted tabular-nums">{when(e.created_at)}</span>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>

        <div className="flex flex-col gap-5">
          <Card title={t("report")}>
            <p className="max-w-2xl text-[13.5px] leading-[1.55] text-ink/80">{t("reportIntro")}</p>
            <Link href={`/app/admin/accounts/${a.id}/report`} prefetch={false} className={`${buttonStyles({ size: "sm", variant: "secondary" })} mt-4`}>
              {t("openReport")}
            </Link>
          </Card>

          {a.status !== "closed" && !self && (
            <Card title={t("lockTitle")}>
              <p className="mb-4 max-w-2xl text-[13.5px] leading-[1.55] text-ink/80">{a.status === "locked" ? t("lockedIntro") : t("lockIntro")}</p>
              <AccountChange id={a.id} name={name} action={a.status === "locked" ? "unlock" : "lock"} change={changeAccount} />
            </Card>
          )}

          <Card title={t("closeTitle")}>
            {a.status === "closed" ? (
              <p className="text-[13.5px] text-muted">{t("closedIntro")}</p>
            ) : (
              <>
                <p className="mb-4 max-w-2xl text-[13.5px] leading-[1.55] text-ink/80">{t("closeIntro")}</p>
                {self ? (
                  <p className="text-[13.5px] text-muted">{t("closeBlockedSelf")}</p>
                ) : a.platform_admin ? (
                  <p className="text-[13.5px] text-muted">{t("closeBlockedAdmin")}</p>
                ) : soleOwner ? (
                  <p className="text-[13.5px] text-muted">{t("closeBlockedOwner")}</p>
                ) : (
                  <AccountChange id={a.id} name={name} action="close" change={changeAccount} />
                )}
              </>
            )}
          </Card>
        </div>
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
