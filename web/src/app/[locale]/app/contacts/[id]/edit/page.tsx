import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PersonForm } from "@/components/contacts/person-form";
import { PageTitle } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { fullName, personToForm } from "@/lib/people/people";
import { loadFields, loadTags, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { createPerson, createTag, updatePerson } from "../../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.personForm");
  return { title: `${t("editTitle")} — Writ` };
}

export default async function EditPersonPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.personForm");
  if (!can(ws.current.role, "person.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const person = orProblem(got, ctx);
  if (!person) throw new Error("person: could not be loaded");
  const [fields, tags] = await Promise.all([loadFields(ctx), loadTags(ctx)]);
  return (
    <div>
      <PageTitle title={t("editTitle")} description={fullName(person) ?? undefined} />
      <PersonForm
        personId={id}
        initial={personToForm(person, fields)}
        fields={fields}
        tags={tags}
        canManageTags={can(ws.current.role, "tag.manage")}
        create={createPerson}
        update={updatePerson}
        createTag={createTag}
      />
    </div>
  );
}
