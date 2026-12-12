"use client";

import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

type Change = "resolve" | "ignore" | "reopen";

/**
 * Resolve, ignore or reopen an error (decision 0079): one click each, no
 * confirmation, as each is undone by another; the API records them in the
 * admin panel's activity. Only the changes its status allows are given.
 */
export function ErrorActions({
  id,
  changes,
  action,
}: {
  id: string;
  changes: Change[];
  action: (locale: string, id: string, change: Change) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.admin.errors");
  const locale = useLocale();
  const { run, pending } = useAction(action);
  const done: Record<Change, string> = { resolve: t("resolved"), ignore: t("ignored"), reopen: t("reopened") };
  return (
    <div className="flex flex-wrap gap-2">
      {changes.map((c, i) => (
        <Button key={c} size="sm" variant={i === 0 ? undefined : "ghost"} pending={pending} onClick={() => void run([locale, id, c], done[c], { not_found: t("gone") })}>
          {t(`change.${c}`)}
        </Button>
      ))}
    </div>
  );
}
