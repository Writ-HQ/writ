import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { notFound } from "next/navigation";

import { DocPage } from "@/components/docs/doc-page";
import { docs } from "@/content/docs";
import { DOC_SLUGS, type DocSlug } from "@/content/docs/nav";
import { legalTitles } from "@/content/legal";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string; slug: string }> };

const isDoc = (s: string): s is DocSlug => (DOC_SLUGS as string[]).includes(s);

export function generateStaticParams() {
  return DOC_SLUGS.map((slug) => ({ slug }));
}

export const dynamicParams = false;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { locale, slug } = await params;
  if (!isDoc(slug) || !hasLocale(routing.locales, locale)) return {};
  const doc = docs[locale][slug];
  return { title: `${doc.title} — Writ`, description: doc.description };
}

export default async function Doc({ params }: Props) {
  const { locale, slug } = await params;
  if (!isDoc(slug) || !hasLocale(routing.locales, locale)) notFound();
  return <DocPage slug={slug} legal={legalTitles(locale)} />;
}
