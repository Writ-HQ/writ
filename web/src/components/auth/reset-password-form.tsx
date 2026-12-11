"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useRef } from "react";

import { resetPassword } from "@/app/[locale]/forgot-password/actions";
import { inputStyle } from "@/components/auth/fields";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import { FORGOT_PASSWORD_PAGE } from "@/lib/auth/paths";
import { resetToken, type ResetView } from "@/lib/auth/reset-flow";

const labelStyle = "mb-1.5 block text-sm font-medium";

/** Chooses a new password with the link in the page's fragment. Signs nobody in. */
export function ResetPasswordForm({ loginHref }: { loginHref: string }) {
  const t = useTranslations("Auth.reset");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(resetPassword, { step: "checking" } satisfies ResetView as ResetView);
  // The link's token, kept only here; taken out of the address bar.
  const token = useRef<string | null>(null);

  const check = () => {
    const form = new FormData();
    form.set("intent", "check");
    form.set("token", token.current ?? "");
    startTransition(() => dispatch(form));
  };

  useEffect(() => {
    if (token.current !== null) return;
    token.current = resetToken(window.location.hash);
    history.replaceState(null, "", window.location.pathname);
    check();
    // Once, when the page opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const error = view.error && (
    <p role="alert" data-reset-error className="mb-5 rounded-[10px] border border-line bg-panel px-3.5 py-3 text-sm">
      {t(`errors.${view.error}`)}
    </p>
  );

  if (view.step === "checking") {
    if (!view.error) {
      return (
        <p role="status" className="text-[15px] text-muted">
          {t("checking")}
        </p>
      );
    }
    return (
      <div>
        {error}
        <button type="button" disabled={pending} onClick={check} className={secondaryButton}>
          {t("tryAgain")}
        </button>
      </div>
    );
  }
  if (view.step === "expired") {
    return (
      <div>
        <p role="alert" data-reset-expired className="text-[15px]">
          {t("expired")}
        </p>
        <Link href={FORGOT_PASSWORD_PAGE} className={`${primaryButton} mt-5`}>
          {t("askAgain")}
        </Link>
      </div>
    );
  }
  if (view.step === "done") {
    return (
      <div>
        <p role="status" data-reset-done className="text-[15px]">
          {t("done")}
        </p>
        <a href={loginHref} className={`${primaryButton} mt-5`}>
          {t("login")}
        </a>
      </div>
    );
  }

  const rules = view.rules;
  const needs = rules
    ? [
        t("rules.length", { count: rules.min_length }),
        ...(rules.uppercase ? [t("rules.uppercase")] : []),
        ...(rules.lowercase ? [t("rules.lowercase")] : []),
        ...(rules.number ? [t("rules.number")] : []),
        ...(rules.symbol ? [t("rules.symbol")] : []),
      ]
    : [];
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        form.set("intent", "set");
        form.set("token", token.current ?? "");
        form.set("locale", locale);
        startTransition(() => dispatch(form));
      }}
    >
      {error}
      <label htmlFor="password" className={labelStyle}>
        {t("passwordLabel")}
      </label>
      <input
        id="password"
        name="password"
        type="password"
        required
        minLength={rules?.min_length}
        maxLength={200}
        autoComplete="new-password"
        autoFocus
        aria-describedby="password-rules"
        className={inputStyle}
      />
      <div id="password-rules" className="mt-2 text-[13px] leading-5 text-muted">
        <p>{t("rules.intro")}</p>
        <ul className="list-disc pl-5">
          {needs.map((need) => (
            <li key={need}>{need}</li>
          ))}
        </ul>
      </div>
      <label htmlFor="again" className={`${labelStyle} mt-5`}>
        {t("againLabel")}
      </label>
      <input id="again" name="again" type="password" required maxLength={200} autoComplete="new-password" className={inputStyle} />
      <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
        {pending ? t("working") : t("save")}
      </button>
    </form>
  );
}
