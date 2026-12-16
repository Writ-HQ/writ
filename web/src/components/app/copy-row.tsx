"use client";

import { useTranslations } from "next-intl";
import { useState, useSyncExternalStore } from "react";

import { Button } from "./button";
import { Input } from "./field";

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
 * A value to copy, such as a public page's link, with a copy button and,
 * for a link, a way to open it.
 */
export function CopyRow({ label, value, openable = true }: { label: string; value: string; openable?: boolean }) {
  const t = useTranslations("App.common");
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
      <span className="text-[14.5px] font-medium text-ink/80">{label}</span>
      <div className="flex gap-2">
        <Input readOnly value={value} aria-label={label} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[14px]" />
        <Button onClick={copy} disabled={!value} aria-live="polite">
          {copied ? t("copied") : t("copy")}
        </Button>
        {value && openable && (
          <a href={value} target="_blank" rel="noopener noreferrer" className="press inline-flex h-9 shrink-0 items-center rounded-lg px-3 text-[15px] font-medium text-ink/70 hover:bg-ink/[0.04] hover:text-ink">
            {t("open")}
          </a>
        )}
      </div>
    </div>
  );
}
