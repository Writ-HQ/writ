"use client";

import { useTranslations } from "next-intl";

import { Link, usePathname } from "@/i18n/navigation";
import { ADMIN_TABS, activeAdminTab } from "@/lib/admin/admin";
import { cn } from "@/lib/cn";

/** The admin panel's tabs (decision 0075), the current one marked. */
export function AdminTabs() {
  const t = useTranslations("App.admin.tabs");
  const active = activeAdminTab(usePathname());
  return (
    <nav aria-label={t("label")} className="flex gap-1 border-b border-line">
      {ADMIN_TABS.map((tab) => (
        <Link
          key={tab.key}
          href={tab.href}
          aria-current={active === tab.key ? "page" : undefined}
          className={cn(
            "-mb-px border-b-2 px-3 py-2 text-[13.5px]",
            active === tab.key ? "border-ink font-medium text-ink" : "border-transparent text-muted hover:text-ink",
          )}
        >
          {t(tab.key)}
        </Link>
      ))}
    </nav>
  );
}
