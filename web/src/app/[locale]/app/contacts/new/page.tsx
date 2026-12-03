import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PersonForm } from "@/components/contacts/person-form";
import { PageTitle } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { emptyPerson } from "@/lib/people/people";
import { loadFields, loadTags } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createPerson, createTag, updatePerson } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.personForm");
  return { title: `${t("addTitle")} — Writ` };
}

export default async function NewPersonPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.personForm");
  if (!can(ws.current.role, "person.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [fields, tags] = await Promise.all([loadFields(ctx), loadTags(ctx)]);
  return (
    <div>
      <PageTitle title={t("addTitle")} description={t("addDescription")} />
      <PersonForm
        personId={null}
        initial={emptyPerson}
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
