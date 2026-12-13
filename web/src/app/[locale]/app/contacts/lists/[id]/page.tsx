import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound, redirect } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { NoAccess } from "@/components/app/states";
import { Card, CardLink } from "@/components/dashboard/kit";
import { DeleteList } from "@/components/lists/delete-list";
import { ListForm } from "@/components/lists/list-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { assigneeNames, filterToForm, summarizeFilter, type Words } from "@/lib/lists/lists";
import { fullName } from "@/lib/people/people";
import { loadFields, loadTags, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { loadListRidings, ridingNames } from "@/lib/places/server";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deleteList, updateList } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

/** How many people the page shows from the list: a glimpse, not the whole list. */
const PREVIEW = 10;

export async function generateMetadata(): Promise<Metadata> {
  // The list's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.list");
  return { title: `${t("metaTitle")} — Writ` };
}

// One list: who is in it now, what it matches (changed in place), who it
// is given to, and deleting it. The preview is the first page of the
// list's people, read after every save, so it always shows the saved list.
export default async function ListPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.list");
  if (!can(role, "list.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  // Without list.manage there is nothing here but the people: show them in Contacts.
  if (!can(role, "list.manage")) redirect(`/${locale}/app/contacts?list=${id}`);

  const path = { tenant_id: ws.current.id, list_id: id };
  const [got, people, tags, fields, ridings] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/lists/{list_id}", { params: { path } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/lists/{list_id}/people", { params: { path, query: { limit: PREVIEW } } })),
    loadTags(ctx),
    loadFields(ctx),
    loadListRidings(ctx),
  ]);
  if (!got.ok && got.status === 404) notFound();
  const list = orProblem(got, ctx);
  if (!list) throw new Error("list: could not be loaded");

  const words = (await getTranslations("App.lists.describe")) as unknown as Words;
  const tp = await getTranslations("App.people");
  const and = new Intl.ListFormat(locale, { type: "conjunction" });
  const names = assigneeNames(list);
  const { values, dropped } = filterToForm(list.filter, tags, fields);
  const seeAll = `/app/contacts?list=${id}`;

  return (
    <div>
      <Link href="/app/contacts/lists" className="text-[14px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <h1 className="text-[26px] font-semibold tracking-[-0.02em]">{list.name}</h1>
          <p className="mt-1 max-w-2xl text-[15px] leading-[1.55] text-muted">{summarizeFilter(list.filter, { tags, fields, districts: ridingNames(ridings, locale) }, words, locale)}</p>
        </div>
        <Link href={seeAll} className={buttonStyles({ variant: "primary" })}>
          {t("openInContacts")}
        </Link>
        <DeleteList listId={id} name={list.name} givenTo={names.length ? { names: and.format(names), count: names.length } : null} remove={deleteList} />
      </div>

      <div className="mt-8 grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
        <div className="flex flex-col gap-5">
          <Card title={t("previewTitle")} hint={t("previewHint")} action={people.ok && people.data.page.next_cursor ? <CardLink href={seeAll}>{t("previewMore")}</CardLink> : undefined}>
            {!people.ok ? (
              <p className="text-[14.5px] text-bad">{t("previewError")}</p>
            ) : people.data.data.length === 0 ? (
              <p className="text-[14.5px] text-muted">{t("previewEmpty")}</p>
            ) : (
              <ul aria-label={t("previewTitle")} className="-my-1.5 divide-y divide-line">
                {people.data.data.map((p) => (
                  <li key={p.id} className="flex items-baseline justify-between gap-3 py-1.5 text-[14.5px]">
                    <Link href={`/app/contacts/${p.id}`} className="truncate font-medium underline-offset-2 hover:underline">
                      {fullName(p) ?? t("unnamed")}
                    </Link>
                    <span className="shrink-0 text-[13.5px] text-muted">
                      <span className="sr-only">{tp("columns.city")}: </span>
                      {p.household?.address.city ?? ""}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Card>
          <Card title={t("volunteersTitle")} hint={t("volunteersHint")}>
            <p className="text-[14.5px]">{names.length ? t("givenTo", { names: and.format(names) }) : t("notGiven")}</p>
            {can(role, "member.read") && (
              <Link href="/app/volunteers" className={`${buttonStyles({ size: "sm" })} mt-3 self-start`}>
                {t("give")}
              </Link>
            )}
          </Card>
        </div>
        <Card title={t("editTitle")}>
          <ListForm
            listId={id}
            initialName={list.name}
            initial={values}
            savedFilter={list.filter}
            dropped={dropped.tags + dropped.fields > 0}
            tags={tags}
            fields={fields}
            ridings={ridings}
            update={updateList}
          />
        </Card>
      </div>
    </div>
  );
}
