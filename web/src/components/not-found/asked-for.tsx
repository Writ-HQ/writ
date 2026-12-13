"use client";

import { useTranslations } from "next-intl";

import { usePathname } from "@/i18n/navigation";

/**
 * The address the visitor asked for, without the language, so they can
 * spot a typing mistake. A not-found page gets no props, so it is read in
 * the browser.
 */
export function AskedFor({ className = "mt-5" }: { className?: string }) {
  const t = useTranslations("NotFound");
  const path = usePathname();
  if (!path || path === "/") return null;
  return (
    <p className={`${className} text-sm text-ink/60`}>
      {t.rich("asked", {
        path: () => <code className="rounded-md bg-white/60 px-1.5 py-0.5 font-mono text-[13px] break-all text-ink/80">{path}</code>,
      })}
    </p>
  );
}
