import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PrintReport } from "@/components/contacts/print-report";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { dayWriter } from "@/lib/breaches/server";
import { collect, PAGE } from "@/lib/people/access-report";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.breaches.register");
  return { title: `${t("metaTitle")} | Writ` };
}

// Every breach the workspace recorded, on one page to print or save as a
// PDF: the register a commissioner may ask to see (decision 0070).
export default async function BreachRegisterPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.breaches");
  if (!can(ws.current.role, "breach.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const all = await collect((cursor) =>
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/breaches", { params: { path: { tenant_id: ws.current.id }, query: { limit: PAGE, cursor } } })),
  );
  if (!all.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const day = await dayWriter(locale);
  const today = todayIn(ws.current.timeZone);
  // Numbered in the order they were recorded.
  const rows = [...all.items].sort((a, b) => a.number - b.number);
  const dash = <span className="text-muted">—</span>;

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-3 print:hidden">
        <Link href="/app/settings/breaches" className="text-[14.5px] text-muted hover:text-ink">
          ← {t("backToList")}
        </Link>
        <PrintReport label={t("printRegister")} fileName={`breach-register-${today}`} />
      </div>
      <p className="mt-3 max-w-2xl text-[15px] leading-[1.55] text-muted print:hidden">{t("register.intro")}</p>

      <article className="mt-6 flex flex-col gap-5 rounded-[20px] bg-white p-8 text-[14.5px] leading-[1.5] ring-1 ring-line print:mt-0 print:p-0 print:ring-0">
        <header>
          <p className="text-muted">{ws.current.name}</p>
          <h1 className="mt-1 text-[22px] font-semibold tracking-[-0.02em]">{t("register.heading")}</h1>
        </header>
        {!all.complete && <p className="text-bad">{t("register.incomplete")}</p>}
        {rows.length === 0 ? (
          <p className="text-muted">{t("none")}</p>
        ) : (
          <table className="w-full border-collapse text-left">
            <thead className="text-[13.5px] text-muted">
              <tr className="border-b border-line">
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.number")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.titleCol")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.noticed")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.people")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.decision")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.commissioner")}</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("register.notified")}</th>
                <th scope="col" className="py-1.5 font-medium">{t("register.status")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((b) => (
                <tr key={b.id} className="break-inside-avoid border-b border-line/70 align-top">
                  <td className="py-1.5 pr-3 tabular-nums">{b.number}</td>
                  <td className="py-1.5 pr-3">
                    <Link href={`/app/settings/breaches/${b.id}/report`} className="hover:underline print:no-underline">
                      {b.title}
                    </Link>
                  </td>
                  <td className="py-1.5 pr-3 whitespace-nowrap">{day(b.discovered_on)}</td>
                  <td className="py-1.5 pr-3 tabular-nums">{b.people_count ?? dash}</td>
                  <td className="py-1.5 pr-3">{t(`decisions.${b.real_risk === null ? "undecided" : b.real_risk ? "yes" : "no"}`)}</td>
                  <td className="py-1.5 pr-3 whitespace-nowrap">{b.commissioner === "none" ? t("commissioners.none") : b.commissioner_reported_on ? day(b.commissioner_reported_on) : dash}</td>
                  <td className="py-1.5 pr-3 whitespace-nowrap">{b.people_notified_on ? day(b.people_notified_on) : dash}</td>
                  <td className="py-1.5">{t(`statuses.${b.status}`)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <footer className="text-[13.5px] text-muted">{t("reportPage.madeBy", { workspace: ws.current.name, date: day(today) })}</footer>
      </article>
    </div>
  );
}
