import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { accountName } from "@/components/admin/account-list";
import { EmptyState, LoadError } from "@/components/app/states";
import { PrintReport } from "@/components/contacts/print-report";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME, eventKey } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string; id: string }> };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.accounts.reportPage");
  return { title: `${t("metaTitle")} — Writ` };
}

// What Writ holds about one account, on one page to print or save as a
// PDF, for the person's request to see it (decision 0078). The API records
// the report in the admin panel's activity before anything is read, and
// nothing shows if it refuses. What workspaces hold about the person is
// each workspace's own access report (decision 0042).
export default async function AdminAccountReportPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.accounts.reportPage");
  const ta = await getTranslations("App.admin.accounts");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);

  if (!UUID.test(id)) return <EmptyState title={ta("notFoundTitle")} body={ta("notFoundBody")} />;
  const got = await callApi(() => api.POST("/v1/admin/accounts/{account_id}/access-report", { params: { path: { account_id: id } } }));
  if (!got.ok && got.status === 404) return <EmptyState title={ta("notFoundTitle")} body={ta("notFoundBody")} />;
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  if (!got.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const r = got.data;
  const a = r.account;
  const eventName = (type: string) => {
    const key = eventKey(type, (k) => ta.has(`eventTypes.${k}` as "eventTypes.user__provisioned"));
    return key ? ta(`eventTypes.${key}` as "eventTypes.user__provisioned") : type;
  };

  return (
    <div className="flex max-w-3xl flex-col gap-6 print:max-w-none">
      <div className="flex flex-wrap items-start justify-between gap-3 print:hidden">
        <Link href={`/app/admin/accounts/${a.id}`} className="text-[14px] font-medium text-accent hover:underline">
          ← {accountName(a, ta)}
        </Link>
        <PrintReport label={t("print")} fileName={`writ-account-${a.id}`} />
      </div>

      <header>
        <h2 className="text-[20px] font-semibold tracking-[-0.01em]">{t("title")}</h2>
        <p className="mt-1 text-[14px] text-muted">{t("generated", { when: when(r.generated_at) })}</p>
      </header>

      <Section title={t("account")}>
        <Facts>
          <Fact label={t("id")}>{a.id}</Fact>
          <Fact label={ta("columns.name")}>{accountName(a, ta)}</Fact>
          <Fact label={ta("email")}>{a.email || ta("noEmail")}</Fact>
          <Fact label={ta("language")}>{ta(`languages.${a.locale}`)}</Fact>
          <Fact label={ta("status")}>{ta(`statuses.${a.status}`)}</Fact>
          <Fact label={ta("created")}>{when(a.created_at)}</Fact>
          {a.locked_at && <Fact label={ta("lockedSince")}>{when(a.locked_at)}</Fact>}
          {a.closed_at && <Fact label={ta("closedSince")}>{when(a.closed_at)}</Fact>}
          {a.platform_admin && <Fact label={ta("admin")}>✓</Fact>}
        </Facts>
      </Section>

      <Section title={t("workspaces")}>
        {r.workspaces.length === 0 ? (
          <p className="text-muted">{t("none")}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {r.workspaces.map((w) => (
              <li key={w.workspace.id}>
                <span className="font-medium">{w.workspace.name}</span> <span className="text-muted">({tk(w.workspace.kind)})</span> — {ta(`roles.${w.role}`)},{" "}
                {ta(`memberStatus.${w.status}`).toLowerCase()} · {when(w.joined_at)}
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Section title={t("created")}>
        {r.created_workspaces.length === 0 ? (
          <p className="text-muted">{t("none")}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {r.created_workspaces.map((c) => (
              <li key={c.workspace.id}>
                <span className="font-medium">{c.workspace.name}</span> <span className="text-muted">({tk(c.workspace.kind)})</span> · {when(c.created_at)}
                {c.trial && <span className="text-muted"> · {t("trial")}</span>}
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Section title={t("terms")}>
        {r.terms.length === 0 ? (
          <p className="text-muted">{t("none")}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {r.terms.map((term) => (
              <li key={`${term.version}-${term.accepted_at}`}>
                {t("termsVersion", { version: term.version })} · {when(term.accepted_at)}
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Section title={t("events")}>
        {r.events.length === 0 ? (
          <p className="text-muted">{t("none")}</p>
        ) : (
          <table className="w-full text-left">
            <tbody className="divide-y divide-line">
              {r.events.map((e) => (
                <tr key={e.id} className="align-top">
                  <td className="py-1.5 pr-3 whitespace-nowrap text-muted tabular-nums">{when(e.created_at)}</td>
                  <td className="py-1.5 pr-3">{eventName(e.type)}</td>
                  <td className="py-1.5 break-words text-muted">
                    {Object.entries(e.details)
                      .map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`)
                      .join(" · ")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Section>

      <p className="text-[13.5px] leading-[1.55] text-muted">{t("note")}</p>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="break-inside-avoid text-[14.5px]">
      <h3 className="mb-2 border-b border-line pb-1.5 text-[15px] font-semibold">{title}</h3>
      {children}
    </section>
  );
}

function Facts({ children }: { children: ReactNode }) {
  return <dl className="grid grid-cols-[minmax(0,12rem)_minmax(0,1fr)] gap-x-4 gap-y-1.5">{children}</dl>;
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted">{label}</dt>
      <dd className="break-words">{children}</dd>
    </>
  );
}
