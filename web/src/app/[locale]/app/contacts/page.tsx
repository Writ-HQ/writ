import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PeopleView } from "@/components/contacts/people-view";
import { PageTitle } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { CONTACTS_PER_PAGE } from "@/lib/paging";
import { languages, toRow, type PersonLanguage } from "@/lib/people/people";
import { loadLists, loadTags, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("contacts")} | Writ` };
}

const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : undefined);

// Everyone the workspace has heard from, or one saved list. Filters by tag
// and language ride in the URL (ids and codes only); search text never
// does, so search runs through a server action. Volunteers see only the
// lists assigned to them.
export default async function ContactsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.people");
  const tn = await getTranslations("Dashboard");
  const title = <PageTitle title={tn("nav.contacts")} description={tn("about.contacts")} />;

  const canRead = can(role, "person.read");
  if (!canRead && !can(role, "list.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const sp = await searchParams;
  const tag = one(sp.tag);
  const lang = one(sp.language);
  const after = one(sp.after);
  const filters = {
    tagId: tag && isId(tag) ? tag : undefined,
    language: lang && (languages as readonly string[]).includes(lang) ? (lang as PersonLanguage) : undefined,
    cursor: after && after.length <= 500 ? after : undefined,
  };

  const [tags, lists] = await Promise.all([loadTags(ctx), loadLists(ctx)]);
  const wanted = one(sp.list);
  const listId = lists.find((l) => l.id === wanted)?.id ?? (canRead ? null : (lists[0]?.id ?? null));

  if (!canRead && !listId) {
    return (
      <div>
        {title}
        <EmptyState className="mt-6" title={t("noListsTitle")} body={t("noListsBody")} />
      </div>
    );
  }

  const page = listId
    ? await callApi(() =>
        ws.api.GET("/v1/tenants/{tenant_id}/lists/{list_id}/people", {
          params: { path: { tenant_id: ws.current.id, list_id: listId }, query: { limit: CONTACTS_PER_PAGE, ...(filters.cursor ? { cursor: filters.cursor } : {}) } },
        }),
      )
    : await callApi(() =>
        ws.api.GET("/v1/tenants/{tenant_id}/people", {
          params: {
            path: { tenant_id: ws.current.id },
            query: {
              limit: CONTACTS_PER_PAGE,
              ...(filters.cursor ? { cursor: filters.cursor } : {}),
              ...(filters.tagId ? { tag_id: filters.tagId } : {}),
              ...(filters.language ? { language: filters.language } : {}),
            },
          },
        }),
      );
  const data = orProblem(page, ctx);

  return (
    <div>
      {title}
      {data ? (
        <PeopleView
          key={`${listId}|${filters.tagId}|${filters.language}|${filters.cursor}`}
          rows={data.data.map(toRow)}
          nextCursor={data.page.next_cursor ?? null}
          tags={tags}
          lists={lists}
          listId={listId}
          filters={{ tagId: filters.tagId ?? null, language: filters.language ?? null }}
          canOpen={canRead}
          canSearch={canRead}
          canAdd={can(role, "person.write")}
          manageLists={can(role, "list.manage")}
          canImport={can(role, "import.manage")}
          canExport={can(role, "export.manage")}
          everyone={canRead}
          search={searchPeople}
        />
      ) : (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      )}
    </div>
  );
}
