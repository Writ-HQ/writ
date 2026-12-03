"use client";

import { useLocale, useTranslations } from "next-intl";
import { toast } from "sonner";

import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/** Deletes a case, then offers to undo it. Owners and admins only (case.delete). */
export function DeleteCase({
  caseId,
  number,
  remove,
  restore,
}: {
  caseId: string;
  number: number;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  restore: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.case");
  const locale = useLocale();
  const router = useRouter();
  const del = useAction(remove);
  const undo = useAction(restore);
  return (
    <ConfirmButton
      size="md"
      variant="danger-ghost"
      title={t("deleteTitle", { number })}
      description={t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const result = await del.run([locale, caseId]);
        if (!result.ok) return false;
        toast.success(t("deleted", { number }), {
          duration: 10_000,
          action: {
            label: t("undo"),
            onClick: () => void undo.run([locale, caseId], t("restored", { number })).then((r) => r.ok && router.push(`/app/casework/${caseId}`)),
          },
        });
        router.push("/app/casework");
        return true;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
