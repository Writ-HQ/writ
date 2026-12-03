"use client";

import { useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { displayPhone, fullName, type DuplicateReason } from "@/lib/people/people";

export type DuplicateRow = { id: string; first_name: string; last_name: string; email: string | null; phone: string | null; reasons: DuplicateReason[] };

/**
 * People who may be this one (decision 0018). Merging keeps this record,
 * brings the other's details, consent history and cases over, and deletes
 * the other for good.
 */
export function DuplicatesPanel({
  personId,
  duplicates,
  canMerge,
  merge,
}: {
  personId: string;
  duplicates: DuplicateRow[];
  canMerge: boolean;
  merge: (locale: string, keepId: string, duplicateId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.duplicates");
  const locale = useLocale();
  const { run } = useAction(merge);
  return (
    <Card title={t("title")} hint={t("hint")}>
      <ul className="flex flex-col divide-y divide-line text-[13.5px]">
        {duplicates.map((d) => {
          const name = fullName(d) ?? t("unnamed");
          return (
            <li key={d.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2.5 first:pt-0 last:pb-0">
              <Link href={`/app/contacts/${d.id}`} className="font-medium underline-offset-2 hover:underline">
                {name}
              </Link>
              <span className="min-w-0 flex-1 truncate text-muted">{[d.email, d.phone && displayPhone(d.phone)].filter(Boolean).join(" · ")}</span>
              <span className="text-[12px] text-muted">{t("same", { reasons: d.reasons.map((r) => t(`reasons.${r}`)).join(", ") })}</span>
              {canMerge && (
                <ConfirmButton
                  title={t("mergeTitle", { name })}
                  description={t("mergeBody", { name })}
                  confirmLabel={t("merge")}
                  danger
                  onConfirm={async () => (await run([locale, personId, d.id], t("merged", { name }))).ok}
                >
                  {t("merge")}
                </ConfirmButton>
              )}
            </li>
          );
        })}
      </ul>
    </Card>
  );
}
