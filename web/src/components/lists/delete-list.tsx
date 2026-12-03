"use client";

import { useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/**
 * Deletes a list after saying what it does: nobody's details change, and
 * whoever was given the list stops seeing the people in it. The API has no
 * undo for this.
 */
export function DeleteList({
  listId,
  name,
  givenTo,
  remove,
}: {
  listId: string;
  name: string;
  /** The team members given the list: their names joined for reading, and how many. */
  givenTo: { names: string; count: number } | null;
  remove: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.list");
  const locale = useLocale();
  const router = useRouter();
  const del = useAction(remove);
  return (
    <ConfirmButton
      size="md"
      variant="danger-ghost"
      title={t("deleteTitle", { name })}
      description={givenTo ? t("deleteBodyGiven", givenTo) : t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const result = await del.run([locale, listId], t("deleted", { name }));
        if (!result.ok) return false;
        router.push("/app/contacts/lists");
        return true;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
