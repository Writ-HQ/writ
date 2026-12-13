"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button, buttonStyles } from "@/components/app/button";
import { Input } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { displayPhone, fullName, type PersonRow } from "@/lib/people/people";

type Search = (locale: string, input: { query: string }) => Promise<ActionResult<{ rows: PersonRow[]; nextCursor: string | null }>>;
type Update = (locale: string, threadId: string, body: unknown) => Promise<ActionResult>;

/**
 * Who the conversation is with among the workspace's people. Meta gives a
 * name and nothing else, so the team links it by hand: found by search,
 * as on the "open a case" page. The search text stays in the page.
 */
export function LinkPerson({
  threadId,
  person,
  canLink,
  canSearch,
  canOpenCase,
  search,
  update,
}: {
  threadId: string;
  person: { id: string; name: string | null; deleted: boolean } | null;
  /** inbox.reply: may link and unlink. */
  canLink: boolean;
  /** person.read: may search the workspace's people. */
  canSearch: boolean;
  /** case.write: may open a case for the person. */
  canOpenCase: boolean;
  search: Search;
  update: Update;
}) {
  const t = useTranslations("App.inbox.link");
  const locale = useLocale();
  const change = useAction(update);
  const find = useAction(search);
  const [query, setQuery] = useState("");
  const [rows, setRows] = useState<PersonRow[] | null>(null);

  if (person) {
    return (
      <div className="flex flex-col gap-3 text-[15.5px]">
        <p>
          {person.deleted ? (
            <span className="text-muted line-through">{person.name ?? t("unnamed")}</span>
          ) : (
            <Link href={`/app/contacts/${person.id}`} className="font-medium underline-offset-2 hover:underline">
              {person.name ?? t("unnamed")}
            </Link>
          )}
        </p>
        {person.deleted && <p className="text-[14.5px] text-muted">{t("deletedPerson")}</p>}
        <div className="flex flex-wrap gap-2">
          {canOpenCase && !person.deleted && (
            <Link href={`/app/casework/new?person=${person.id}`} className={buttonStyles({ size: "sm" })}>
              {t("openCase")}
            </Link>
          )}
          {canLink && (
            <Button size="sm" variant="ghost" pending={change.pending} onClick={() => void change.run([locale, threadId, { clear: ["person_id"] }], t("unlinked"))}>
              {t("unlink")}
            </Button>
          )}
        </div>
      </div>
    );
  }

  if (!canLink || !canSearch) return <p className="text-[15.5px] text-muted">{t("notLinked")}</p>;

  return (
    <div className="flex flex-col gap-3 text-[15.5px]">
      <p className="text-muted">{t("hint")}</p>
      <form
        role="search"
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!query.trim()) return;
          void find.run([locale, { query: query.trim() }]).then((r) => r.ok && setRows(r.data.rows));
        }}
      >
        <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={200} placeholder={t("searchPlaceholder")} aria-label={t("searchLabel")} autoComplete="off" />
        <Button type="submit" pending={find.pending}>
          {t("search")}
        </Button>
      </form>
      {rows !== null &&
        (rows.length === 0 ? (
          <p className="text-muted">
            {t("noMatches")}{" "}
            <Link href="/app/contacts/new" className="font-medium text-ink underline-offset-2 hover:underline">
              {t("addPerson")}
            </Link>
          </p>
        ) : (
          <ul role="list" className="flex max-h-72 flex-col divide-y divide-line overflow-y-auto">
            {rows.map((p) => (
              <li key={p.id} className="flex items-center justify-between gap-3 py-2">
                <span className="min-w-0">
                  <span className="block font-medium">{fullName(p) ?? t("unnamed")}</span>
                  <span className="block truncate text-[14px] text-muted">{[p.email, p.phone && displayPhone(p.phone), p.city].filter(Boolean).join(" · ")}</span>
                </span>
                <Button size="sm" pending={change.pending} onClick={() => void change.run([locale, threadId, { person_id: p.id }], t("linked")).then((r) => r.ok && setRows(null))}>
                  {t("link")}
                </Button>
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}
