import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { DocsHome } from "@/components/docs/docs-home";
import { legalTitles } from "@/content/legal";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Docs");
  return { title: `${t("tabs.docs")} — Writ`, description: t("subtitle") };
}

export default async function Docs({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <DocsHome legal={legalTitles(locale)} />;
}
