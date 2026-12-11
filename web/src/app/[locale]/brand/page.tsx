import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { BrandPage } from "@/components/brand/brand-page";
import { legalTitles } from "@/content/legal";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Brand");
  return { title: `${t("bar")} — Writ`, description: t("subtitle") };
}

// How Writ looks and sounds, and its logo to download (public/brand).
export default async function Brand({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <BrandPage legal={legalTitles(locale)} />;
}
