import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { OrganisationForm } from "@/components/organisations/organisation-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { toFormValues } from "@/lib/organisations/organisations";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { updateOrganisation } from "../../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.organisations.form");
  return { title: `${t("editTitle")} — Writ` };
}

export default async function EditOrganisationPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.organisations.form");
  if (!can(ws.current.role, "person.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/organisations/{organisation_id}", { params: { path: { tenant_id: ws.current.id, organisation_id: id } } }),
  );
  if (!got.ok && got.status === 404) notFound();
  const org = orProblem(got, ctx);
  if (!org) throw new Error("organisation: could not be loaded");
  return (
    <div>
      <Link href={`/app/contacts/organisations/${id}`} className="text-[13px] text-muted hover:text-ink">
        ← {t("backTo", { name: org.name })}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("editTitle")} />
      </div>
      <Card className="mt-6 max-w-2xl">
        <OrganisationForm organisationId={id} initial={toFormValues(org)} update={updateOrganisation} cancelHref={`/app/contacts/organisations/${id}`} />
      </Card>
    </div>
  );
}
