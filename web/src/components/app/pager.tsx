import { useTranslations } from "next-intl";
import Link from "next/link";

import { cn } from "@/lib/cn";

import { pageHref } from "@/lib/paging";

import { buttonStyles } from "./button";

// Paging through a list the API pages with cursors: forward one page at a
// time, or back to the first. The cursor rides in the URL (`after`), so a
// page can be reloaded or shared; it carries ids only, never what was
// searched for.

export function Pager({ path, params, nextCursor, className }: { path: string; params: URLSearchParams; nextCursor?: string | null; className?: string }) {
  const t = useTranslations("App.pager");
  const onFirst = !params.get("after");
  if (onFirst && !nextCursor) return null;
  return (
    <nav aria-label={t("label")} className={cn("flex items-center justify-end gap-2", className)}>
      {!onFirst && (
        <Link href={pageHref(path, params, null)} className={buttonStyles({ size: "sm", variant: "ghost" })}>
          {t("first")}
        </Link>
      )}
      {nextCursor && (
        <Link href={pageHref(path, params, nextCursor)} className={buttonStyles({ size: "sm" })}>
          {t("next")}
        </Link>
      )}
    </nav>
  );
}
