"use client";

import { useTranslations } from "next-intl";
import { useState, useSyncExternalStore } from "react";

import { Button } from "@/components/app/button";
import { Input } from "@/components/app/field";
import { embedSnippet, formLink } from "@/lib/forms/forms";

const noop = () => () => {};

/** This web app's origin, once in the browser (the server does not know it). */
export function useOrigin(): string | null {
  return useSyncExternalStore(
    noop,
    () => window.location.origin,
    () => null,
  );
}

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

export function CopyRow({ label, value, openable = true }: { label: string; value: string; openable?: boolean }) {
  const t = useTranslations("App.forms.link");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-medium text-ink/80">{label}</span>
      <div className="flex gap-2">
        <Input readOnly value={value} aria-label={label} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[12.5px]" />
        <Button onClick={copy} disabled={!value} aria-live="polite">
          {copied ? t("copied") : t("copy")}
        </Button>
        {value && openable && (
          <a href={value} target="_blank" rel="noopener noreferrer" className="inline-flex h-9 shrink-0 items-center rounded-lg px-3 text-[13.5px] font-medium text-ink/70 hover:bg-ink/[0.04] hover:text-ink">
            {t("open")}
          </a>
        )}
      </div>
    </div>
  );
}
