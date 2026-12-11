"use client";

import { useTranslations } from "next-intl";

import { inputStyle } from "@/components/auth/fields";
import { PasswordInput } from "@/components/auth/password-input";
import type { PasswordRules } from "@/lib/auth/reset-flow";

const labelStyle = "mb-1.5 block text-sm font-medium";

/** A new password, twice, with what it must have: for a reset and a new account. */
export function NewPasswordFields({ rules, label, again }: { rules: PasswordRules | undefined; label: string; again: string }) {
  const t = useTranslations("Auth.reset.rules");
  const needs = rules
    ? [
        t("length", { count: rules.min_length }),
        ...(rules.uppercase ? [t("uppercase")] : []),
        ...(rules.lowercase ? [t("lowercase")] : []),
        ...(rules.number ? [t("number")] : []),
        ...(rules.symbol ? [t("symbol")] : []),
      ]
    : [];
  return (
    <>
      <label htmlFor="password" className={labelStyle}>
        {label}
      </label>
      <PasswordInput
        id="password"
        name="password"
        required
        minLength={rules?.min_length}
        maxLength={200}
        autoComplete="new-password"
        autoFocus
        aria-describedby="password-rules"
        className={inputStyle}
      />
      <div id="password-rules" className="mt-2 text-[13px] leading-5 text-muted">
        <p>{t("intro")}</p>
        <ul className="list-disc pl-5">
          {needs.map((need) => (
            <li key={need}>{need}</li>
          ))}
        </ul>
      </div>
      <label htmlFor="again" className={`${labelStyle} mt-5`}>
        {again}
      </label>
      <PasswordInput id="again" name="again" required maxLength={200} autoComplete="new-password" className={inputStyle} />
    </>
  );
}
