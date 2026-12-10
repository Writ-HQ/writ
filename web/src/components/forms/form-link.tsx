"use client";

import { useTranslations } from "next-intl";

import { CopyRow, useOrigin } from "@/components/app/copy-row";
import { embedSnippet, formLink } from "@/lib/forms/forms";

/**
 * A form's public links, in English and French, each with a copy button.
 * The page itself also lets a visitor switch language.
 */
export function FormLinks({ formKey, titles }: { formKey: string; titles: { en: string; fr: string } }) {
  const t = useTranslations("App.forms.link");
  const origin = useOrigin();
  return (
    <div className="flex flex-col gap-3">
      {(["en", "fr"] as const).map((lang) => (
        <CopyRow key={lang} label={t(lang)} value={origin ? formLink(origin, lang, formKey) : ""} />
      ))}
      <details className="group mt-1">
        <summary className="cursor-pointer text-[13px] font-medium text-ink/80 hover:text-ink">{t("embed")}</summary>
        <p className="mt-2 text-[12.5px] leading-[1.5] text-muted">{t("embedHint")}</p>
        <div className="mt-3 flex flex-col gap-3">
          {(["en", "fr"] as const).map((lang) => (
            <CopyRow key={lang} label={t(lang)} value={origin ? embedSnippet(origin, lang, formKey, titles[lang]) : ""} openable={false} />
          ))}
        </div>
      </details>
    </div>
  );
}
