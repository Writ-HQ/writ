"use client";

import { useLocale, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { Input } from "@/components/app/field";
import { EmptyState } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { Organisation } from "@/lib/organisations/organisations";
import { displayPhone } from "@/lib/people/people";

type Search = (locale: string, query: string) => Promise<ActionResult<Organisation[]>>;

/**
 * The workspace's organisations by name, a page at a time, and a search
 * that keeps its text out of the URL.
 */
export function OrganisationsView({ initial, nextCursor, search }: { initial: Organisation[]; nextCursor: string | null; search: Search }) {
  const t = useTranslations("App.organisations");
  const fullPath = useFullPathname();
  const params = useSearchParams();
  const locale = useLocale();
  const { run, pending } = useAction(search);
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Organisation[] | null>(null);
  const shown = found ?? initial;

  return (
    <div className="flex flex-col gap-4">
      <form
        role="search"
        className="flex max-w-md gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!query.trim()) {
            setFound(null);
            return;
          }
          void run([locale, query.trim()]).then((r) => r.ok && setFound(r.data));
        }}
      >
        <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={200} placeholder={t("searchPlaceholder")} aria-label={t("searchLabel")} autoComplete="off" />
        <Button type="submit" pending={pending}>
          {t("search")}
        </Button>
      </form>
      {shown.length === 0 ? (
        <EmptyState title={found ? t("noMatches") : t("emptyTitle")} body={found ? undefined : t("emptyBody")} />
      ) : (
        <ul aria-label={t("tableLabel")} className="divide-y divide-line overflow-hidden rounded-[20px] bg-white ring-1 ring-line">
          {shown.map((o) => (
            <li key={o.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3.5">
              <Link href={`/app/contacts/organisations/${o.id}`} className="text-[16px] font-medium underline-offset-2 hover:underline">
                {o.name}
              </Link>
              <span className="text-[14.5px] text-muted">{[o.email, o.phone && displayPhone(o.phone)].filter(Boolean).join(" · ")}</span>
            </li>
          ))}
        </ul>
      )}
      {!found && <Pager path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />}
    </div>
  );
}
