"use client";

import { useTranslations } from "next-intl";
import { useEffect, useState } from "react";

/** Copies the page's text, as Markdown, or saves it as a file. */
export function CopyPage({ markdown, file }: { markdown: string; file: string }) {
  const t = useTranslations("Help");
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");

  useEffect(() => {
    if (state === "idle") return;
    const timer = setTimeout(() => setState("idle"), 2000);
    return () => clearTimeout(timer);
  }, [state]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(markdown);
      setState("copied");
    } catch {
      setState("failed");
    }
  };

  const save = () => {
    const url = URL.createObjectURL(new Blob([markdown], { type: "text/markdown" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = file;
    a.click();
    URL.revokeObjectURL(url);
  };

  const part = "flex h-9 items-center transition-colors hover:text-ink focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ink";
  return (
    <div className="inline-flex shrink-0 items-center rounded-full bg-white text-[13px] font-medium text-ink/75 ring-1 ring-line">
      <button type="button" onClick={() => void copy()} className={`${part} gap-2 rounded-l-full pr-3 pl-4`}>
        <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinejoin="round" aria-hidden="true">
          {state === "copied" ? <path d="M3 8.5l3.5 3.5L13 5" strokeLinecap="round" /> : <path d="M5.5 5.5h8v8h-8zM10.5 5.5v-3h-8v8h3" />}
        </svg>
        <span aria-live="polite">{state === "copied" ? t("copied") : state === "failed" ? t("copyFailed") : t("copy")}</span>
      </button>
      <span aria-hidden="true" className="h-5 w-px bg-line" />
      <button type="button" onClick={save} aria-label={t("save")} title={t("save")} className={`${part} rounded-r-full pr-4 pl-3`}>
        <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <rect x="1" y="3" width="14" height="10" rx="2" />
          <path d="M3.5 10V6l2 2.2L7.5 6v4M11.5 6v4M10 8.6l1.5 1.5L13 8.6" />
        </svg>
      </button>
    </div>
  );
}
