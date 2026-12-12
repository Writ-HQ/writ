import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { ListForm } from "@/components/lists/list-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { emptyFilterForm } from "@/lib/lists/lists";
import { loadFields, loadTags } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { loadListRidings } from "@/lib/places/server";
import { requireWorkspace } from "@/lib/workspace/server";

import { createList } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.listForm");
  return { title: `${t("newTitle")} — Writ` };
}

// Making a list: a name and who is in it. Once saved, the list's page
// shows who matches.
export default async function NewListPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.listForm");
  if (!can(ws.current.role, "list.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [tags, fields, ridings] = await Promise.all([loadTags(ctx), loadFields(ctx), loadListRidings(ctx)]);

  return (
    <div>
      <Link href="/app/contacts/lists" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <Card className="mt-6 max-w-3xl">
        <ListForm listId={null} initialName="" initial={emptyFilterForm} savedFilter={null} dropped={false} tags={tags} fields={fields} ridings={ridings} create={createList} />
      </Card>
    </div>
  );
}
