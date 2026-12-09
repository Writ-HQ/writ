"use client";

import { useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/** Deletes an organisation after asking; everyone linked to it is unlinked. */
export function DeleteOrganisation({ organisationId, people, remove }: { organisationId: string; people: number; remove: (locale: string, id: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.organisations");
  const locale = useLocale();
  const router = useRouter();
  const { run } = useAction(remove);
  return (
    <ConfirmButton
      variant="danger-ghost"
      size="md"
      danger
      title={t("deleteTitle")}
      description={people > 0 ? t("deleteBodyLinked", { count: people }) : t("deleteBody")}
      confirmLabel={t("delete")}
      onConfirm={async () => {
        const result = await run([locale, organisationId], t("deleted"));
        if (result.ok) router.push("/app/contacts/organisations");
        return result.ok;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
