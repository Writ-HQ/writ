import { useLocale, useTranslations } from "next-intl";

import { HelpTabs, type NavGroup } from "@/components/help/help-layout";
import { docs } from "@/content/docs";
import { DOC_GROUPS, NEW_DOCS, type DocSlug } from "@/content/docs/nav";
import type { Locale } from "@/i18n/routing";

/** The tabs over the documentation and the changelog. */
export function ResourceTabs({ current }: { current: "docs" | "changelog" }) {
  const t = useTranslations("Docs");
  return (
    <HelpTabs
      label={t("resources")}
      tabs={(["docs", "changelog"] as const).map((key) => ({ label: t(`tabs.${key}`), href: `/${key}`, current: key === current }))}
    />
  );
}

/** The documentation's pages, for the sidebar. */
export function useDocGroups(current: DocSlug | "introduction"): NavGroup[] {
  const t = useTranslations("Docs");
  const locale = useLocale() as Locale;
  return DOC_GROUPS.map(({ key, pages }) => ({
    title: t(`groups.${key}`),
    links: [
      ...(key === "start" ? [{ label: t("introduction"), href: "/docs", current: current === "introduction" }] : []),
      ...pages.map((slug) => ({
        label: docs[locale][slug].title,
        href: `/docs/${slug}`,
        current: slug === current,
        badge: NEW_DOCS.has(slug) ? t("new") : undefined,
      })),
    ],
  }));
}
