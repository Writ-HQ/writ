"use client";

import { useLocale, useTranslations } from "next-intl";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { SignupFormStatus } from "@/lib/forms/forms";

/** Opening or closing a form, for owners and admins (form.manage). */
export function OpenClose({
  formId,
  status,
  mailReady,
  update,
}: {
  formId: string;
  status: SignupFormStatus;
  mailReady: boolean;
  update: (locale: string, formId: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.forms.form");
  const locale = useLocale();
  const save = useAction(update);
  if (status === "open") {
    return (
      <ConfirmButton size="md" title={t("closeTitle")} description={t("closeBody")} confirmLabel={t("close")} onConfirm={async () => (await save.run([locale, formId, { status: "closed" }], t("closed"))).ok}>
        {t("close")}
      </ConfirmButton>
    );
  }
  return (
    <Button variant="primary" pending={save.pending} disabled={!mailReady} title={mailReady ? undefined : t("needsMail")} onClick={() => void save.run([locale, formId, { status: "open" }], t("opened"))}>
      {t("open")}
    </Button>
  );
}

/** Deleting a form takes its page down at once; there is no undo (decision 0023). */
export function DeleteForm({ formId, name, remove }: { formId: string; name: string; remove: (locale: string, id: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.forms.form");
  const locale = useLocale();
  const router = useRouter();
  const del = useAction(remove);
  return (
    <ConfirmButton
      size="md"
      variant="danger-ghost"
      title={t("deleteTitle", { name })}
      description={t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const result = await del.run([locale, formId]);
        if (!result.ok) return false;
        toast.success(t("deleted", { name }));
        router.push("/app/forms");
        return true;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
