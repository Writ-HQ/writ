"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { inputStyle } from "./fields";
import { PasswordInput } from "./password-input";
import { checkPassword, type Strength } from "../../lib/auth/password-strength";
import type { PasswordRules } from "../../lib/auth/reset-flow";

const labelStyle = "mb-1.5 block text-sm font-medium";

/** The bar's colour for each strength. */
const fill: Record<Strength, string> = {
  empty: "bg-line",
  weak: "bg-red-500",
  fair: "bg-amber-500",
  good: "bg-lime-600",
  strong: "bg-emerald-600",
};
const word: Record<Strength, string> = {
  empty: "text-muted",
  weak: "text-red-600",
  fair: "text-amber-700",
  good: "text-lime-700",
  strong: "text-emerald-700",
};

/**
 * A new password, twice, for a reset and a new account: what it must have,
 * ticked off as it is typed, and a bar for how strong it looks, with the
 * one thing to do next. Only advice; Zitadel applies the rules.
 */
export function NewPasswordFields({ rules, label, again }: { rules: PasswordRules | undefined; label: string; again: string }) {
  const t = useTranslations("Auth.reset.rules");
  const ts = useTranslations("Auth.reset.strength");
  const [value, setValue] = useState("");
  const check = checkPassword(value, rules);
  const min = rules?.min_length ?? 8;
  const needWords = { length: t("length", { count: min }), uppercase: t("uppercase"), lowercase: t("lowercase"), number: t("number"), symbol: t("symbol") };
  const tip = check.tip && (check.tip === "length" ? ts("tips.length", { count: min }) : ts(`tips.${check.tip}`));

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
        aria-describedby="password-strength password-rules"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        className={inputStyle}
      />
      <div id="password-strength" data-password-strength={check.strength} className="mt-2.5">
        <div aria-hidden="true" className="flex gap-1">
          {[1, 2, 3, 4].map((part) => (
            <span key={part} className={`h-1.5 flex-1 rounded-full transition-colors ${part <= check.score ? fill[check.strength] : "bg-line"}`} />
          ))}
        </div>
        {check.strength !== "empty" && (
          <p aria-live="polite" className="mt-1.5 text-[13px] leading-5">
            <span className={`font-medium ${word[check.strength]}`}>
              {ts("label")}: {ts(check.strength)}
            </span>
            {tip && <span className="text-muted"> · {tip}</span>}
          </p>
        )}
      </div>
      <div id="password-rules" className="mt-2 text-[13px] leading-5 text-muted">
        <p>{t("intro")}</p>
        <ul className="mt-0.5 flex flex-col gap-0.5">
          {check.needs.map((need) => (
            <li key={need.key} data-met={need.met || undefined} className={`flex items-center gap-1.5 ${need.met ? "text-emerald-700" : ""}`}>
              <span aria-hidden="true" className="inline-flex w-3.5 justify-center">
                {need.met ? "✓" : "•"}
              </span>
              {needWords[need.key]}
              {need.met && <span className="sr-only"> ({ts("met")})</span>}
            </li>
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
