"use client";

import { useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { Dialog } from "@/components/app/dialog";
import { Link, useRouter } from "@/i18n/navigation";

export type SearchItem = { label: string; href: string; note?: string };

// Letters without their accents, so "securite" finds "Sécurité".
const plain = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

/** Finds the site's pages and common questions by their names. Opens with the button, or Cmd or Ctrl and K. */
export function SiteSearch({ items }: { items: SearchItem[] }) {
  const t = useTranslations("Help.search");
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const change = (next: boolean) => {
    setOpen(next);
    setQuery("");
  };

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "k" || !(e.metaKey || e.ctrlKey)) return;
      e.preventDefault();
      setOpen(true);
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  const wanted = plain(query.trim());
  const found = items.filter((i) => plain(i.label).includes(wanted));
  const first = found[0];

  return (
    <>
      <button
        type="button"
        aria-label={t("open")}
        onClick={() => change(true)}
        className="flex size-9 items-center justify-center rounded-full bg-chrome text-[13.5px] text-ink/60 ring-1 ring-line transition-colors hover:text-ink lg:w-60 lg:justify-start lg:gap-2 lg:px-3.5"
      >
        <Magnifier />
        <span className="hidden flex-1 text-left lg:block">{t("open")}</span>
        <kbd aria-hidden="true" className="hidden rounded-[5px] bg-white px-1.5 py-px font-sans text-[11px] ring-1 ring-line lg:block">
          ⌘K
        </kbd>
      </button>
      <Dialog open={open} onOpenChange={change} title={t("title")} className="top-24 translate-y-0 sm:max-w-lg">
        <form
          role="search"
          onSubmit={(e) => {
            e.preventDefault();
            if (!first) return;
            change(false);
            router.push(first.href);
          }}
        >
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("placeholder")}
            aria-label={t("placeholder")}
            autoFocus
            className="h-11 w-full rounded-[10px] border border-line px-3.5 text-[15px] outline-none placeholder:text-faint focus:border-ink focus:ring-3 focus:ring-ink/10"
          />
        </form>
        <ul className="mt-3 max-h-[50dvh] overflow-y-auto">
          {found.map((i) => (
            <li key={i.href + i.label}>
              <Link href={i.href} onClick={() => change(false)} className="flex items-baseline justify-between gap-4 rounded-lg px-3 py-2 text-[14px] hover:bg-accent-soft focus-visible:bg-accent-soft focus-visible:outline-none">
                {i.label}
                {i.note && <span className="shrink-0 text-[12px] text-muted">{i.note}</span>}
              </Link>
            </li>
          ))}
        </ul>
        <p role="status" className="px-3 text-[14px] text-muted">
          {found.length === 0 ? t("none", { query }) : ""}
        </p>
      </Dialog>
    </>
  );
}

function Magnifier() {
  return (
    <svg className="size-4 shrink-0" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" aria-hidden="true">
      <circle cx="7" cy="7" r="4.5" />
      <path d="M10.5 10.5 14 14" />
    </svg>
  );
}
