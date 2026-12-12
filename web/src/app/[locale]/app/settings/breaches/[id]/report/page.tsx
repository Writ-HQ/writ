import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { LoadError, NoAccess } from "@/components/app/states";
import { PrintReport } from "@/components/contacts/print-report";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { reportFileName } from "@/lib/breaches/breaches";
import { dayWriter, loadBreach, periodWriter } from "@/lib/breaches/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.breaches.reportPage");
  return { title: `${t("metaTitle")} — Writ` };
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="break-inside-avoid">
      <h2 className="font-semibold">{title}</h2>
      <div className="mt-1 whitespace-pre-line">{children}</div>
    </section>
  );
}

// One breach as the facts a commissioner's breach report asks for
// (decision 0070), to print or save as a PDF. Owners only. It holds no
// names of the people affected, as the record holds none.
export default async function BreachReportPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.breaches");
  if (!can(ws.current.role, "breach.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const b = await loadBreach({ ...ws, locale }, id);
  if (b === "missing") notFound();
  if (!b) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;

  const r = (key: Parameters<typeof t>[0], values?: Record<string, string | number>) => t(key, values);
  const day = await dayWriter(locale);
  const period = (await periodWriter(locale))(b.occurred_from, b.occurred_to);
  const format = await getFormatter();
  const today = todayIn(ws.current.timeZone);
  const empty = <span className="text-muted">{r("reportPage.empty")}</span>;
  const text = (s: string) => (s.trim() ? s : empty);
  const answer = (label: string, a: string | null) => (
    <li>
      {label} {a ? r(`answers.${a}` as Parameters<typeof t>[0]) : empty}
    </li>
  );
  const level = (label: string, l: string | null) => (
    <li>
      {label} {l ? r(`levels.${l}` as Parameters<typeof t>[0]) : empty}
    </li>
  );

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-3 print:hidden">
        <Link href={`/app/settings/breaches/${id}`} className="text-[13px] text-muted hover:text-ink">
          ← {t("number", { number: b.number })}
        </Link>
        <PrintReport label={t("printReport")} fileName={reportFileName(b.number, today)} />
      </div>
      <p className="mt-3 max-w-2xl text-[13.5px] leading-[1.55] text-muted print:hidden">{r("reportPage.intro")}</p>

      <article className="mt-6 flex flex-col gap-5 rounded-[20px] bg-white p-8 text-[13.5px] leading-[1.55] ring-1 ring-line print:mt-0 print:p-0 print:ring-0">
        <header>
          <p className="text-muted">{ws.current.name}</p>
          <h1 className="mt-1 text-[22px] font-semibold tracking-[-0.02em]">
            {r("reportPage.heading")} {t("number", { number: b.number })}: {b.title}
          </h1>
          <p className="mt-1 text-muted">{t(`statuses.${b.status}`)}</p>
        </header>
        <Part title={r("reportPage.circumstances")}>{text(b.circumstances)}</Part>
        <Part title={r("reportPage.when")}>
          {period ?? r("reportPage.unknown")}. {r("reportPage.noticed", { date: day(b.discovered_on) })}.
        </Part>
        <Part title={r("reportPage.information")}>
          {b.information.length ? b.information.map((i) => r(`informations.${i}` as Parameters<typeof t>[0])).join(", ") : empty}
          {b.information_notes.trim() && <p className="mt-1">{b.information_notes}</p>}
        </Part>
        <Part title={r("reportPage.people")}>
          {b.people_count === null ? empty : `${format.number(b.people_count)} (${r(b.people_count_exact ? "reportPage.exact" : "reportPage.estimate")})`}
        </Part>
        <Part title={r("reportPage.steps")}>{text(b.steps_taken)}</Part>
        <Part title={r("reportPage.assessment")}>
          <ul className="list-disc pl-5">
            {answer(r("fields.encrypted"), b.encrypted)}
            {answer(r("fields.recovered"), b.recovered)}
            {answer(r("fields.malicious"), b.malicious)}
            {level(r("fields.sensitivity"), b.sensitivity)}
            {level(r("fields.likelihood"), b.misuse_likelihood)}
          </ul>
          <p className="mt-2 font-medium">
            {r(b.real_risk === null ? "fields.decisionUndecided" : b.real_risk ? "fields.decisionYes" : "fields.decisionNo")}
          </p>
          {b.assessment_notes.trim() && <p className="mt-1">{b.assessment_notes}</p>}
        </Part>
        <Part title={r("reportPage.commissioner")}>
          {b.commissioner ? r(`commissioners.${b.commissioner}` as Parameters<typeof t>[0]) : empty}
          {b.commissioner_reported_on && <>. {r("reportPage.reportedOn", { date: day(b.commissioner_reported_on) })}</>}
        </Part>
        <Part title={r("reportPage.notifying")}>
          {b.people_notified_on ? r("reportPage.notifiedOn", { date: day(b.people_notified_on) }) : r("reportPage.notYet")}
          {b.notified_how.length > 0 && <>: {b.notified_how.map((h) => r(`notifiedHows.${h}` as Parameters<typeof t>[0])).join(", ")}</>}
        </Part>
        <Part title={r("reportPage.contact")}>{b.contact_name.trim() || b.contact_email.trim() ? [b.contact_name, b.contact_email].filter((s) => s.trim()).join(", ") : empty}</Part>
        <footer className="text-[12px] text-muted">{r("reportPage.madeBy", { workspace: ws.current.name, date: day(today) })}</footer>
      </article>
    </div>
  );
}
