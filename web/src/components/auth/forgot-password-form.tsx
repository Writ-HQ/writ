"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState } from "react";

import { askForReset } from "@/app/[locale]/forgot-password/actions";
import { inputStyle } from "@/components/auth/fields";
import { primaryButton } from "@/components/auth/styles";
import type { ForgotView } from "@/lib/auth/reset-flow";

/** Asks for the email address to send a reset link to. Says the same whether or not it has an account. */
export function ForgotPasswordForm() {
  const t = useTranslations("Auth.forgot");
  const te = useTranslations("Auth.reset.errors");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(askForReset, { step: "ask" } satisfies ForgotView as ForgotView);

  if (view.step === "sent") {
    return (
      <div role="status" data-reset-sent className="space-y-3 text-[15px]">
        <p>{t("sent")}</p>
        <p className="text-sm text-muted">{t("sentHelp")}</p>
      </div>
    );
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        form.set("locale", locale);
        startTransition(() => dispatch(form));
      }}
    >
      {view.error && (
        <p role="alert" data-reset-error className="mb-5 rounded-[10px] border border-line bg-panel px-3.5 py-3 text-sm">
          {te(view.error)}
        </p>
      )}
      <label htmlFor="email" className="mb-1.5 block text-sm font-medium">
        {t("emailLabel")}
      </label>
      <input id="email" name="email" type="email" required maxLength={200} autoComplete="username" autoFocus className={inputStyle} />
      <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
        {pending ? t("working") : t("send")}
      </button>
    </form>
  );
}
