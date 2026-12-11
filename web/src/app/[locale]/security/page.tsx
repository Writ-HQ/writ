import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { SecurityPage } from "@/components/security/security-page";
import { legalTitles } from "@/content/legal";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Security");
  return { title: `${t("bar")} — Writ`, description: t("subtitle") };
}

// How Writ protects what organisations keep in it. Every claim must be
// true of what is built (docs/before-launch.md).
export default async function Security({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <SecurityPage legal={legalTitles(locale)} />;
}
