"use client";

import { useLocale, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useMemo, useState, type FormEvent } from "react";

import { Button, buttonStyles } from "@/components/app/button";
import { columnsFor, DataTable } from "@/components/app/data-table";
import { Input, Select } from "@/components/app/field";
import { Pager } from "@/components/app/pager";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { displayPhone, fullName, languages, type PersonLanguage, type PersonRow, type SavedList, type Tag } from "@/lib/people/people";

type SearchResult = { rows: PersonRow[]; nextCursor: string | null };
type Search = (locale: string, input: { query: string; tagId?: string; language?: string; cursor?: string }) => Promise<ActionResult<SearchResult>>;

const helper = columnsFor<PersonRow>();

/**
 * The people list: saved lists on the side, filters and search above the
 * table. Filters change the URL; a search runs in the page, and its text
 * stays out of the URL and history.
 */
export function PeopleView({
  rows,
  nextCursor,
  tags,
  lists,
  listId,
  filters,
  canOpen,
  canSearch,
  canAdd,
  canImport = false,
  canExport = false,
  manageLists = false,
  everyone,
  search,
}: {
  rows: PersonRow[];
  nextCursor: string | null;
  tags: Tag[];
  lists: SavedList[];
  listId: string | null;
  filters: { tagId: string | null; language: PersonLanguage | null };
  /** Whether the role may open a person (person.read). */
  canOpen: boolean;
  canSearch: boolean;
  canAdd: boolean;
  canImport?: boolean;
  canExport?: boolean;
  /** Whether the role may make and change lists (list.manage): links to the lists' own pages. */
  manageLists?: boolean;
  /** Whether "Everyone" is offered (person.read), or only saved lists. */
  everyone: boolean;
  search: Search;
}) {
  const t = useTranslations("App.people");
  const tl = useTranslations("App.languages");
  const locale = useLocale();
  const router = useRouter();
  const fullPath = useFullPathname();
  const params = useSearchParams();

  const [query, setQuery] = useState("");
  const [found, setFound] = useState<(SearchResult & { query: string }) | null>(null);
  const { run, pending } = useAction(search);

  const columns = useMemo(
    () =>
      helper.columns([
        helper.display({
          id: "name",
          header: () => t("columns.name"),
          cell: ({ row }) => {
            const name = fullName(row.original) ?? t("unnamed");
            return canOpen ? (
              <Link href={`/app/contacts/${row.original.id}`} className="font-medium text-ink underline-offset-2 hover:underline">
                {name}
              </Link>
            ) : (
              <span className="font-medium">{name}</span>
            );
          },
        }),
        helper.accessor("email", { header: () => t("columns.email"), cell: ({ getValue }) => <span className="text-ink/75">{getValue() ?? ""}</span> }),
        helper.accessor("phone", {
          header: () => t("columns.phone"),
          cell: ({ getValue }) => {
            const v = getValue();
            return <span className="whitespace-nowrap text-ink/75">{v ? displayPhone(v) : ""}</span>;
          },
        }),
        helper.accessor("city", { header: () => t("columns.city"), cell: ({ getValue }) => <span className="text-ink/75">{getValue() ?? ""}</span> }),
        helper.accessor("tags", {
          header: () => t("columns.tags"),
          cell: ({ getValue }) => (
            <span className="flex flex-wrap gap-1">
              {getValue().map((tag) => (
                <span key={tag.id} className="rounded-full bg-ink/[0.05] px-2 py-0.5 text-[12px] text-ink/70">
                  {tag.name}
                </span>
              ))}
            </span>
          ),
        }),
      ]),
    [t, canOpen],
  );

  /** Changes one filter in the URL and goes back to the first page. */
  const setFilter = (key: "tag" | "language" | "list", value: string | null) => {
    const next = new URLSearchParams(params);
    next.delete("after");
    if (value) next.set(key, value);
    else next.delete(key);
    if (key === "list") {
      next.delete("tag");
      next.delete("language");
    }
    const q = next.toString();
    router.push(q ? `/app/contacts?${q}` : "/app/contacts");
  };

  const runSearch = async (cursor?: string) => {
    const q = cursor && found ? found.query : query.trim();
    if (!q) return;
    const result = await run([locale, { query: q, ...(filters.tagId ? { tagId: filters.tagId } : {}), ...(filters.language ? { language: filters.language } : {}), ...(cursor ? { cursor } : {}) }]);
    if (!result.ok) return;
    setFound((prev) => ({ query: q, rows: cursor && prev ? [...prev.rows, ...result.data.rows] : result.data.rows, nextCursor: result.data.nextCursor }));
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!query.trim()) setFound(null);
    else void runSearch();
  };

  const shown = found ? found.rows : rows;
  const listName = lists.find((l) => l.id === listId)?.name;

  return (
    <div className="mt-6 flex flex-col gap-6 lg:flex-row">
      {(lists.length > 0 || everyone || manageLists) && (
        <nav aria-label={t("listsLabel")} className="lg:w-52 lg:shrink-0">
          <p className="px-2.5 pb-1.5 text-[11.5px] font-medium text-faint">{t("listsTitle")}</p>
          <ul className="flex gap-1 overflow-x-auto lg:flex-col">
            {everyone && (
              <li>
                <ListLink on={!listId} onClick={() => setFilter("list", null)}>
                  {t("everyone")}
                </ListLink>
              </li>
            )}
            {lists.map((l) => (
              <li key={l.id}>
                <ListLink on={l.id === listId} onClick={() => setFilter("list", l.id)}>
                  {l.name}
                </ListLink>
              </li>
            ))}
          </ul>
          {manageLists && (
            <Link href="/app/contacts/lists" className="mt-1 block px-2.5 py-[7px] text-[13px] font-medium text-accent underline-offset-2 hover:underline">
              {t("allLists")}
            </Link>
          )}
        </nav>
      )}

      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          {canSearch && !listId && (
            <form role="search" onSubmit={submit} className="flex min-w-[16rem] flex-1 gap-2">
              <Input
                type="search"
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value);
                  if (!e.target.value) setFound(null);
                }}
                placeholder={t("searchPlaceholder")}
                aria-label={t("searchLabel")}
                autoComplete="off"
                maxLength={200}
              />
              <Button type="submit" pending={pending && !found}>
                {t("search")}
              </Button>
            </form>
          )}
          {!listId && tags.length > 0 && (
            <Select aria-label={t("tagFilter")} value={filters.tagId ?? ""} onChange={(e) => setFilter("tag", e.target.value || null)} className="w-auto min-w-[9rem]">
              <option value="">{t("allTags")}</option>
              {tags.map((tag) => (
                <option key={tag.id} value={tag.id}>
                  {tag.name}
                </option>
              ))}
            </Select>
          )}
          {!listId && everyone && (
            <Select aria-label={t("languageFilter")} value={filters.language ?? ""} onChange={(e) => setFilter("language", e.target.value || null)} className="w-auto min-w-[9rem]">
              <option value="">{t("allLanguages")}</option>
              {languages.map((l) => (
                <option key={l} value={l}>
                  {tl(l)}
                </option>
              ))}
            </Select>
          )}
          {(canSearch || canAdd || canImport || canExport) && (
            <div className="ml-auto flex gap-2">
              {canSearch && (
                <Link href="/app/contacts/organisations" className={buttonStyles({})}>
                  {t("organisations")}
                </Link>
              )}
              {canImport && (
                <Link href="/app/contacts/import" className={buttonStyles({})}>
                  {t("import")}
                </Link>
              )}
              {canExport && (
                <Link href="/app/contacts/export" className={buttonStyles({})}>
                  {t("export")}
                </Link>
              )}
              {canAdd && (
                <Link href="/app/contacts/new" className={buttonStyles({ variant: "primary" })}>
                  {t("add")}
                </Link>
              )}
            </div>
          )}
        </div>

        {listId && manageLists && (
          <p className="mt-3 text-[13px]">
            <Link href={`/app/contacts/lists/${listId}`} className="font-medium text-ink underline-offset-2 hover:underline">
              {t("aboutList")}
            </Link>
          </p>
        )}

        {found && (
          <p role="status" className="mt-4 flex items-center gap-2 text-[13.5px] text-muted">
            {t("searchResults", { count: found.rows.length, more: found.nextCursor ? "yes" : "no" })}
            <button
              type="button"
              className="font-medium text-ink underline-offset-2 hover:underline"
              onClick={() => {
                setFound(null);
                setQuery("");
              }}
            >
              {t("clearSearch")}
            </button>
          </p>
        )}

        <DataTable
          className="mt-4"
          columns={columns}
          data={shown}
          label={listName ? t("tableLabelList", { list: listName }) : t("tableLabel")}
          empty={found ? t("noMatches") : listId ? t("emptyList") : filters.tagId || filters.language ? t("noneFiltered") : t("empty")}
        />

        {found ? (
          found.nextCursor && (
            <div className="mt-4 flex justify-end">
              <Button size="sm" pending={pending} onClick={() => void runSearch(found.nextCursor!)}>
                {t("more")}
              </Button>
            </div>
          )
        ) : (
          <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
        )}
      </div>
    </div>
  );
}

function ListLink({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={on ? "page" : undefined}
      className={cn(
        "w-full truncate rounded-lg px-2.5 py-[7px] text-left text-[13.5px] whitespace-nowrap transition-colors",
        on ? "bg-accent-soft font-medium text-accent-deep" : "text-ink/65 hover:bg-ink/[0.04] hover:text-ink",
      )}
    >
      {children}
    </button>
  );
}
