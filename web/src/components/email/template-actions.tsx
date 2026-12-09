"use client";

import { useLocale, useTranslations } from "next-intl";

import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";

import { NameButton } from "./name-button";
import { useMailAction } from "./use-mail-action";

type Start = (locale: string, templateId: string, name: unknown) => Promise<ActionResult<{ id: string }>>;
type Save = (locale: string, mailingId: string, name: unknown) => Promise<ActionResult<{ id: string }>>;

/** Starts a new draft from a template, named as the user chooses, and opens it. */
export function UseTemplateButton({ templateId, name, start, variant = "primary" }: { templateId: string; name: string; start: Start; variant?: "primary" | "secondary" }) {
  const t = useTranslations("App.email.templates");
  const locale = useLocale();
  const router = useRouter();
  const action = useMailAction(start, "save");
  return (
    <NameButton
      variant={variant}
      size="sm"
      title={t("useTitle")}
      description={t("useBody")}
      label={t("mailingName")}
      submitLabel={t("useConfirm")}
      defaultName={name}
      pending={action.pending}
      onSubmit={async (n) => {
        const result = await action.run([locale, templateId, n], t("started"));
        if (result.ok) router.push(`/app/email/${result.data.id}`);
        return result.ok;
      }}
    >
      {t("use")}
    </NameButton>
  );
}

/** Saves a mailing's saved text as a new template. */
export function SaveAsTemplateButton({ mailingId, name, disabled, save }: { mailingId: string; name: string; disabled?: boolean; save: Save }) {
  const t = useTranslations("App.email.templates");
  const locale = useLocale();
  const action = useMailAction(save, "template");
  return (
    <NameButton
      size="sm"
      disabled={disabled}
      title={t("saveAsTitle")}
      description={t("saveAsBody")}
      label={t("templateName")}
      submitLabel={t("saveAsConfirm")}
      defaultName={name}
      pending={action.pending}
      onSubmit={async (n) => (await action.run([locale, mailingId, n], t("savedAs"))).ok}
    >
      {t("saveAs")}
    </NameButton>
  );
}
