import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { allPages } from "@/lib/api/pages";
import { assigneeNames, summarizeFilter, type Words } from "@/lib/lists/lists";
import { loadFields, loadTags, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { loadListRidings, ridingNames } from "@/lib/places/server";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.lists");
  return { title: `${t("title")} — Writ` };
}

// Every list in the workspace (decision 0017), each said in plain words,
// with who it is given to. A member without list.manage sees only the
// lists given to them, as the API returns.
export default async function ListsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.lists");
  const manage = can(role, "list.manage");
  const back = (
    <Link href="/app/contacts" className="text-[13px] text-muted hover:text-ink">
      ← {t("back")}
    </Link>
  );
  const make = manage ? (
    <Link href="/app/contacts/lists/new" className={buttonStyles({ variant: "primary" })}>
      {t("make")}
    </Link>
  ) : undefined;
  const title = <PageTitle title={t("title")} description={manage ? t("description") : t("descriptionReadOnly")} action={make} />;

  if (!can(role, "list.read")) {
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

  const [got, tags, fields, ridings] = await Promise.all([
    allPages((query) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/lists", { params: { path: { tenant_id: ws.current.id }, query } }))),
    loadTags(ctx),
    loadFields(ctx),
    manage ? loadListRidings(ctx) : [],
  ]);
  const lists = orProblem(got, ctx);
  const words = (await getTranslations("App.lists.describe")) as unknown as Words;
  const and = new Intl.ListFormat(locale, { type: "conjunction" });

  return (
    <div>
      {back}
      <div className="mt-3">{title}</div>
      {!lists ? (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      ) : lists.length === 0 ? (
        <EmptyState className="mt-6" title={t("emptyTitle")} body={manage ? t("emptyBody") : t("emptyBodyReadOnly")} action={make} />
      ) : (
        <ul aria-label={t("tableLabel")} className="mt-6 divide-y divide-line overflow-hidden rounded-[20px] bg-white ring-1 ring-line">
          {lists.map((l) => {
            const names = assigneeNames(l);
            return (
              <li key={l.id} className="flex flex-wrap items-center gap-x-6 gap-y-2 px-5 py-4">
                <div className="min-w-0 flex-1">
                  {manage ? (
                    <Link href={`/app/contacts/lists/${l.id}`} className="text-[14.5px] font-medium underline-offset-2 hover:underline">
                      {l.name}
                    </Link>
                  ) : (
                    <p className="text-[14.5px] font-medium">{l.name}</p>
                  )}
                  {/* Without person.read there are no tag or field names to say it with. */}
                  {manage && <p className="mt-0.5 text-[13px] text-muted">{summarizeFilter(l.filter, { tags, fields, districts: ridingNames(ridings, locale) }, words, locale)}</p>}
                  {manage && <p className="mt-0.5 text-[12.5px] text-faint">{names.length ? t("givenTo", { names: and.format(names) }) : t("notGiven")}</p>}
                </div>
                <Link href={`/app/contacts?list=${l.id}`} className={buttonStyles({ size: "sm" })}>
                  {t("seePeople")}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
