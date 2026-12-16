"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRef } from "react";
import { toast } from "sonner";

import { ConfirmButton } from "@/components/app/dialog";
import { LOGOUT_ROUTE } from "@/lib/auth/paths";

import { SettingsCard } from "./settings-card";

export type SignOutEverywhereResult = { ok: true } | { ok: false; error: "not_set_up" | "failed" };

/**
 * Ends every login of the person's, this one too (decision 0069): for a
 * lost phone or a shared computer. Once the API has ended them, this
 * browser signs out at Zitadel as the log-out button does.
 */
export function SignOutEverywhere({ end }: { end: (locale: string) => Promise<SignOutEverywhereResult> }) {
  const t = useTranslations("App.signInMethods.signOutEverywhere");
  const locale = useLocale();
  const form = useRef<HTMLFormElement>(null);

  const confirm = async () => {
    const result = await end(locale);
    if (!result.ok) {
      toast.error(t(result.error === "not_set_up" ? "notSetUp" : "failed"));
      return false;
    }
    form.current?.requestSubmit();
    return true;
  };

  return (
    <SettingsCard headingId="sign-out-everywhere" title={t("title")} body={t("body")}>
      <ConfirmButton title={t("confirmTitle")} description={t("confirmBody")} confirmLabel={t("confirm")} onConfirm={confirm} danger>
        {t("button")}
      </ConfirmButton>
      <form ref={form} method="post" action={LOGOUT_ROUTE} hidden>
        <input type="hidden" name="locale" value={locale} />
      </form>
    </SettingsCard>
  );
}
