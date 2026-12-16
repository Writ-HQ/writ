"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { Link } from "@/i18n/navigation";
import { CATEGORIES, type Integration, type IntegrationCategory } from "@/lib/integrations/catalog";

import { BrandMark } from "./brand-marks";

// The integrations page: a row of every logo, a heading, then tabs by
// category (with counts) over cards. An available card links to where it
// is set up, for a role that may; otherwise it says who can. Planned ones
// say "Coming soon", their text faded; every logo is in its own colours.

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
          <span key={i.key} className="grid size-14 place-items-center rounded-2xl bg-white ring-1 ring-line">
            <BrandMark mark={i.mark} className="size-7" />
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
        <span className="grid size-11 shrink-0 place-items-center rounded-xl bg-panel">
          <BrandMark mark={item.mark} className="size-6" />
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
            <Link href={item.href} className="press flex h-9 items-center rounded-full bg-ink/[0.05] px-4 text-[14.5px] font-medium hover:bg-ink/[0.09]">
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
