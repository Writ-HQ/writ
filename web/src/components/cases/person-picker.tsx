"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Input } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { displayPhone, fullName, type PersonRow } from "@/lib/people/people";

type Search = (locale: string, input: { query: string }) => Promise<ActionResult<{ rows: PersonRow[]; nextCursor: string | null }>>;

/**
 * Finds the person a case (or membership) is for, each found one linking
 * to `hrefPrefix` and their id. The search text stays in the page, never
 * the URL.
 */
export function PersonPicker({ search, hrefPrefix = "/app/casework/new?person=" }: { search: Search; hrefPrefix?: string }) {
  const t = useTranslations("App.caseForm");
  const locale = useLocale();
  const { run, pending } = useAction(search);
  const [query, setQuery] = useState("");
  const [rows, setRows] = useState<PersonRow[] | null>(null);
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      <form
        role="search"
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!query.trim()) return;
          void run([locale, { query: query.trim() }]).then((r) => r.ok && setRows(r.data.rows));
        }}
      >
        <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={200} placeholder={t("searchPlaceholder")} aria-label={t("searchLabel")} autoComplete="off" />
        <Button type="submit" pending={pending}>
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
          <ul role="list" className="flex flex-col divide-y divide-line">
            {rows.map((p) => (
              <li key={p.id}>
                <Link href={`${hrefPrefix}${p.id}`} className="flex flex-wrap items-baseline gap-x-3 py-2 hover:text-accent-deep">
                  <span className="font-medium">{fullName(p) ?? t("unnamed")}</span>
                  <span className="text-[12.5px] text-muted">{[p.email, p.phone && displayPhone(p.phone), p.city].filter(Boolean).join(" · ")}</span>
                </Link>
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}
