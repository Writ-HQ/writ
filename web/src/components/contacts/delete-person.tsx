"use client";

import { useLocale, useTranslations } from "next-intl";
import { toast } from "sonner";

import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/**
 * Deletes a person, then offers to undo it. Deleting is never for good
 * here (decision 0012): only the operator's purge tool removes people.
 */
export function DeletePerson({
  personId,
  name,
  remove,
  restore,
}: {
  personId: string;
  name: string | null;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  restore: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.person");
  const locale = useLocale();
  const router = useRouter();
  const del = useAction(remove);
  const undo = useAction(restore);
  const who = name ?? t("unnamed");
  return (
    <ConfirmButton
      size="md"
      variant="danger-ghost"
      title={t("deleteTitle", { name: who })}
      description={t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const result = await del.run([locale, personId]);
        if (!result.ok) return false;
        toast.success(t("deleted", { name: who }), {
          duration: 10_000,
          action: {
            label: t("undo"),
            onClick: () => {
              void undo.run([locale, personId], t("restored", { name: who })).then((r) => r.ok && router.push(`/app/contacts/${personId}`));
            },
          },
        });
        router.push("/app/contacts");
        return true;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
