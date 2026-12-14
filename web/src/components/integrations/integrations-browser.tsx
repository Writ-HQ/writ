"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { BrandLogo } from "@/components/landing/brand-logos";
import { Link } from "@/i18n/navigation";
import { CATEGORIES, type Integration, type IntegrationCategory, type Mark } from "@/lib/integrations/catalog";

// The integrations page: a row of every logo, a heading, then tabs by
// category (with counts) over cards. An available card links to where it
// is set up, for a role that may; otherwise it says who can. Planned ones
// are faded and say "Coming soon".

export type IntegrationView = Integration & { canSetUp: boolean };

export function IntegrationsBrowser({ items }: { items: IntegrationView[] }) {
  const t = useTranslations("App.integrations");
  const [tab, setTab] = useState<IntegrationCategory | "all">("all");
  const used = CATEGORIES.filter((c) => items.some((i) => i.category === c));
  const groups = tab === "all" ? used : [tab];

  return (
    <div>
      <div className="flex flex-wrap justify-center gap-3" aria-hidden="true">
        {items.map((i) => (
          <span key={i.key} className={`grid size-14 place-items-center rounded-2xl bg-white ring-1 ring-line ${i.status === "soon" ? "text-ink/30" : "text-ink"}`}>
            <MarkIcon mark={i.mark} className="size-7" />
          </span>
        ))}
      </div>
      <div className="mx-auto mt-10 max-w-xl text-center">
        <h2 className="text-[26px] leading-tight font-semibold tracking-[-0.03em]">{t("heroTitle")}</h2>
        <p className="mt-3 text-[16px] leading-[1.55] text-muted">{t("heroBody")}</p>
      </div>

      <div role="tablist" aria-label={t("tabsLabel")} className="mt-12 flex flex-wrap gap-1.5">
        {(["all", ...used] as const).map((c) => {
          const count = c === "all" ? items.length : items.filter((i) => i.category === c).length;
          const on = tab === c;
          return (
            <button
              key={c}
              type="button"
              role="tab"
              aria-selected={on}
              onClick={() => setTab(c)}
              className={`flex h-9 items-center gap-1.5 rounded-full px-3.5 text-[14.5px] font-medium transition-colors ${on ? "bg-ink/[0.06] text-ink" : "text-muted hover:text-ink"}`}
            >
              {c === "all" ? t("all") : t(`categories.${c}`)}
              <span className="text-faint tabular-nums">{count}</span>
            </button>
          );
        })}
      </div>

      {groups.map((c) => (
        <section key={c} className="mt-9">
          <h3 className="text-[17px] font-semibold tracking-[-0.01em]">{t(`categories.${c}`)}</h3>
          <ul className="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {items
              .filter((i) => i.category === c)
              .map((i) => (
                <Card key={i.key} item={i} />
              ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

function Card({ item }: { item: IntegrationView }) {
  const t = useTranslations("App.integrations");
  const soon = item.status === "soon";
  const name = item.name ?? t(`items.${item.key as "api" | "webhooks"}.name`);
  return (
    <li className="flex flex-col rounded-[20px] bg-white p-5 ring-1 ring-line/80 shadow-[0_1px_0_rgb(15_23_42/0.02),0_10px_30px_-18px_rgb(15_23_42/0.14)]">
      <div className="flex items-start gap-3">
        <span className={`grid size-11 shrink-0 place-items-center rounded-xl bg-panel ${soon ? "text-ink/35" : "text-ink"}`}>
          <MarkIcon mark={item.mark} className="size-6" />
        </span>
        <div className="min-w-0">
          <p className={`text-[16px] font-semibold tracking-[-0.01em] ${soon ? "text-ink/55" : ""}`}>{name}</p>
          <p className="text-[14px] text-muted">{t(`items.${item.key}.tagline`)}</p>
        </div>
      </div>
      <p className={`mt-3 flex-1 text-[14.5px] leading-[1.55] ${soon ? "text-ink/45" : "text-ink/75"}`}>{t(`items.${item.key}.body`)}</p>
      <div className="mt-4 flex min-h-9 items-center justify-between gap-3 border-t border-line/80 pt-3">
        {soon ? (
          <span className="flex items-center gap-1.5 text-[14px] text-muted">
            <span aria-hidden="true" className="size-1.5 rounded-full bg-ink/25" />
            {t("soon")}
          </span>
        ) : item.canSetUp && item.href ? (
          <>
            <span className="flex items-center gap-1.5 text-[14px] text-good">
              <span aria-hidden="true" className="size-1.5 rounded-full bg-good" />
              {t("available")}
            </span>
            <Link href={item.href} className="flex h-9 items-center rounded-full bg-ink/[0.05] px-4 text-[14.5px] font-medium hover:bg-ink/[0.09]">
              {t("setUp")}
            </Link>
          </>
        ) : (
          <span className="text-[14px] text-muted">{t("askAdmin")}</span>
        )}
      </div>
    </li>
  );
}

const PLAIN: Record<Exclude<Mark, Parameters<typeof BrandLogo>[0]["name"]>, string> = {
  // A payment card, for Helcim, which Simple Icons does not carry.
  card: "M2 7a3 3 0 0 1 3-3h14a3 3 0 0 1 3 3v1H2V7Zm0 4h20v6a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3v-6Zm3 4.5a1 1 0 0 0 1 1h4a1 1 0 1 0 0-2H6a1 1 0 0 0-1 1Z",
  // Four squares, in one colour, for Microsoft (its own colours are on the sign-in buttons).
  microsoft: "M1 1h10.5v10.5H1zM12.5 1H23v10.5H12.5zM1 12.5h10.5V23H1zM12.5 12.5H23V23H12.5z",
  // Angle brackets, for the API.
  code: "M8.7 5.3a1 1 0 0 1 0 1.4L3.4 12l5.3 5.3a1 1 0 1 1-1.4 1.4l-6-6a1 1 0 0 1 0-1.4l6-6a1 1 0 0 1 1.4 0Zm6.6 0a1 1 0 0 1 1.4 0l6 6a1 1 0 0 1 0 1.4l-6 6a1 1 0 1 1-1.4-1.4l5.3-5.3-5.3-5.3a1 1 0 0 1 0-1.4Z",
  // Three joined dots, for webhooks.
  webhook: "M12 2a4 4 0 0 1 1.9 7.52l2.66 4.6A4 4 0 1 1 15 21.46a1 1 0 0 1 .17-1.99A2 2 0 1 0 14.72 15l-3.5-6.05a1 1 0 0 1 .5-1.44A2 2 0 1 0 9.5 6.3a1 1 0 1 1-1.86-.73A4 4 0 0 1 12 2ZM6 14a1 1 0 0 1 0 2 2 2 0 1 0 2 2 1 1 0 0 1 1-1h6.2a1 1 0 1 1 0 2H8.9A4 4 0 1 1 6 14Z",
  // A map pin, for Canada Post's address lookup.
  pin: "M12 2a8 8 0 0 1 8 8c0 5.4-6.3 11.2-7.4 12.1a1 1 0 0 1-1.2 0C10.3 21.2 4 15.4 4 10a8 8 0 0 1 8-8Zm0 5a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z",
};

function MarkIcon({ mark, className }: { mark: Mark; className: string }) {
  if (mark in PLAIN) {
    return (
      <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" focusable="false" className={className}>
        <path d={PLAIN[mark as keyof typeof PLAIN]} />
      </svg>
    );
  }
  return <BrandLogo name={mark as Parameters<typeof BrandLogo>[0]["name"]} className={className} />;
}
