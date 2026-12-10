import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PersonPicker } from "@/components/cases/person-picker";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { MembershipForm } from "@/components/memberships/membership-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { hasMemberships, loadTypes } from "@/lib/memberships/server";
import { fullName } from "@/lib/people/people";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "../../contacts/actions";
import { createMembership } from "../actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ person?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.memberships");
  return { title: `${t("newTitle")} — Writ` };
}

// Making someone a member: first the person (from their page, or found by
// search), then the type and how the first term was paid.
export default async function NewMembershipPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasMemberships(ws)) notFound();
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.memberships");
  if (!can(ws.current.role, "membership.write") || !can(ws.current.role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { person: wanted } = await searchParams;
  const personId = typeof wanted === "string" && isId(wanted) ? wanted : null;
  const person = personId
    ? await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: personId } } }))
    : null;
  const types = person?.ok ? await loadTypes(ctx) : [];

  return (
    <div>
      <Link href="/app/memberships" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <div className="mt-6 flex max-w-3xl flex-col gap-5">
        {person?.ok ? (
          <>
            <Card title={t("form.person")}>
              <p className="flex items-center justify-between gap-3 text-[14px]">
                <span className="font-medium">{fullName(person.data) ?? t("table.unnamed")}</span>
                <Link href="/app/memberships/new" className="text-[13px] text-muted underline-offset-2 hover:text-ink hover:underline">
                  {t("form.changePerson")}
                </Link>
              </p>
            </Card>
            <Card title={t("form.details")}>
              {types === null ? (
                <LoadError title={t("loadError")} body={t("loadErrorBody")} />
              ) : (
                <MembershipForm personId={person.data.id} types={types} today={todayIn(ws.current.timeZone)} create={createMembership} />
              )}
            </Card>
          </>
        ) : (
          <Card title={t("form.whoFor")} hint={t("form.whoForHint")}>
            {person && <p className="mb-3 text-[13px] text-bad">{t("form.personGone")}</p>}
            <PersonPicker search={searchPeople} hrefPrefix="/app/memberships/new?person=" />
          </Card>
        )}
      </div>
    </div>
  );
}
