import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { ChangelogPage } from "@/components/changelog/changelog-page";
import { legalTitles } from "@/content/legal";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Changelog");
  return { title: `${t("title")} — Writ`, description: t("subtitle") };
}

// What has changed in Writ; the entries are in src/content/changelog.
export default async function Changelog({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <ChangelogPage legal={legalTitles(locale)} />;
}
