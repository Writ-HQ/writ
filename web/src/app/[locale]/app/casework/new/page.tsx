import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { CaseForm } from "@/components/cases/case-form";
import { PersonPicker } from "@/components/app/person-picker";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { emptyCase } from "@/lib/cases/cases";
import { loadCaseTeam, loadTopics } from "@/lib/cases/server";
import { fullName } from "@/lib/people/people";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "../../contacts/actions";
import { createCase } from "../actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ person?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.caseForm");
  return { title: `${t("openTitle")} — Writ` };
}

// Opening a case: first the person it is for (from their page, or found by
// search), then what they need.
export default async function NewCasePage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.caseForm");
  if (!can(ws.current.role, "case.write") || !can(ws.current.role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { person: wanted } = await searchParams;
  const personId = typeof wanted === "string" && isId(wanted) ? wanted : null;
  const person = personId
    ? await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: personId } } }))
    : null;
  const [topics, team] = person?.ok ? await Promise.all([loadTopics(ctx), loadCaseTeam(ctx)]) : [[], []];

  return (
    <div>
      <Link href="/app/casework" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("openTitle")} description={t("openDescription")} />
      </div>
      <div className="mt-6 flex max-w-3xl flex-col gap-5">
        {person?.ok ? (
          <>
            <Card title={t("person")}>
              <p className="flex items-center justify-between gap-3 text-[14px]">
                <span className="font-medium">{fullName(person.data) ?? t("unnamed")}</span>
                <Link href="/app/casework/new" className="text-[13px] text-muted underline-offset-2 hover:text-ink hover:underline">
                  {t("changePerson")}
                </Link>
              </p>
            </Card>
            <Card title={t("details")}>
              <CaseForm personId={person.data.id} caseId={null} initial={emptyCase} topics={topics} team={team} create={createCase} />
            </Card>
          </>
        ) : (
          <Card title={t("whoFor")} hint={t("whoForHint")}>
            {person && <p className="mb-3 text-[13px] text-bad">{t("personGone")}</p>}
            <PersonPicker search={searchPeople} hrefPrefix="/app/casework/new?person=" />
          </Card>
        )}
      </div>
    </div>
  );
}
