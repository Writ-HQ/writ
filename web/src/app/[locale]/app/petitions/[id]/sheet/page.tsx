import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PrintReport } from "@/components/contacts/print-report";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { collect, PAGE } from "@/lib/people/access-report";
import { fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { petitionTitle, sheetFileName } from "@/lib/petitions/petitions";
import { hasPetitions } from "@/lib/petitions/server";
import { paragraphs } from "@/lib/public-api";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.petitions.sheet");
  return { title: `${t("metaTitle")} — Writ` };
}

// Read outside the component: the time is taken once per request.
const rightNow = () => new Date();

// A petition and everyone who signed it, on one page to print or save as
// a PDF, to hand to whom it is addressed (decision 0068). Owners and
// admins only; the API records the sheet in the audit log before any
// name is read, and nothing shows if it refuses.
export default async function PetitionSheetPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasPetitions(ws)) notFound();
  const t = await getTranslations("App.petitions.sheet");
  if (!can(ws.current.role, "petition.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const path = { tenant_id: ws.current.id, petition_id: id };
  const recorded = await callApi(() => ws.api.POST("/v1/tenants/{tenant_id}/petitions/{petition_id}/signature-sheet", { params: { path } }));
  if (!recorded.ok && recorded.status === 404) notFound();
  const petition = recorded.ok ? orProblem(await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/petitions/{petition_id}", { params: { path } })), { ...ws, locale }) : null;
  const signatures = petition
    ? await collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/petitions/{petition_id}/signatures", { params: { path, query: { limit: PAGE, cursor } } })))
    : null;
  if (!petition || !signatures?.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;

  const format = await getFormatter();
  const now = rightNow();
  const zone = ws.current.timeZone;
  const day = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeZone: zone });
  // Oldest first, numbered, as a sheet is read.
  const rows = [...signatures.items].reverse();

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-3 print:hidden">
        <Link href={`/app/petitions/${id}`} className="text-[13px] text-muted hover:text-ink">
          ← {t("back")}
        </Link>
        <PrintReport label={t("print")} fileName={sheetFileName(now.toISOString().slice(0, 10))} />
      </div>
      <p className="mt-3 max-w-2xl text-[13.5px] leading-[1.55] text-muted print:hidden">{t("intro")}</p>

      <article className="mt-6 flex flex-col gap-6 rounded-[20px] bg-white p-8 text-[13.5px] leading-[1.55] ring-1 ring-line print:mt-0 print:p-0 print:ring-0">
        <header>
          <p className="text-muted">{ws.current.name}</p>
          <h1 className="mt-1 text-[22px] font-semibold tracking-[-0.02em]">{petitionTitle(petition, locale)}</h1>
          {petition.addressed_to && <p className="mt-1">{t("to", { to: petition.addressed_to })}</p>}
        </header>
        {(["en", "fr"] as const).map((lang) => {
          const title = lang === "en" ? petition.title_en : petition.title_fr;
          const statement = lang === "en" ? petition.statement_en : petition.statement_fr;
          if (!title || !statement.trim()) return null;
          return (
            <section key={lang} lang={lang} className="break-inside-avoid">
              {petition.title_en && petition.title_fr && <h2 className="font-semibold">{title}</h2>}
              {paragraphs(statement).map((p, i) => (
                <p key={i} className="mt-2 whitespace-pre-line">
                  {p}
                </p>
              ))}
            </section>
          );
        })}
        <section>
          <h2 className="font-semibold">{t("signedBy", { count: rows.length })}</h2>
          {!signatures.complete && <p className="mt-1 text-bad">{t("incomplete")}</p>}
          <table className="mt-3 w-full border-collapse text-left">
            <thead className="text-[12.5px] text-muted">
              <tr className="border-b border-line">
                <th scope="col" className="w-10 py-1.5 pr-3 font-medium">#</th>
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("name")}</th>
                {petition.ask_postal_code && <th scope="col" className="py-1.5 pr-3 font-medium">{t("postalCode")}</th>}
                <th scope="col" className="py-1.5 pr-3 font-medium">{t("date")}</th>
                {petition.ask_comment && <th scope="col" className="py-1.5 font-medium">{t("comment")}</th>}
              </tr>
            </thead>
            <tbody>
              {rows.map((s, i) => (
                <tr key={s.id} className="break-inside-avoid border-b border-line/70 align-top">
                  <td className="py-1.5 pr-3 tabular-nums text-muted">{i + 1}</td>
                  <td className="py-1.5 pr-3">{s.person.deleted ? t("deleted") : (fullName(s.person) ?? t("unnamed"))}</td>
                  {petition.ask_postal_code && <td className="py-1.5 pr-3 whitespace-nowrap">{s.postal_code ?? ""}</td>}
                  <td className="py-1.5 pr-3 whitespace-nowrap">{day(s.signed_at)}</td>
                  {petition.ask_comment && <td className="py-1.5 whitespace-pre-line">{s.comment ?? ""}</td>}
                </tr>
              ))}
            </tbody>
          </table>
        </section>
        <footer className="text-[12px] text-muted">{t("madeBy", { workspace: ws.current.name, date: day(now.toISOString()) })}</footer>
      </article>
    </div>
  );
}
