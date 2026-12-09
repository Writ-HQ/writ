import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { notFound } from "next/navigation";

import { DevelopersPage } from "@/components/developers/developers-page";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { devGuides } from "@/content/developers";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

// The developer guide, public: API keys, requests, pages, errors, webhooks
// and a link to the reference the API serves at /v1/openapi.json
// (decision 0058).
export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) return {};
  const g = devGuides[locale];
  return { title: `${g.title} — Writ`, description: g.description };
}

export default async function Developers({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const apiUrl = process.env.NEXT_PUBLIC_API_URL?.replace(/\/+$/, "") || null;
  return (
    <>
      <AnnouncementBar />
      <Navbar />
      <main>
        <DevelopersPage guide={devGuides[locale]} apiUrl={apiUrl} />
      </main>
      <Footer />
    </>
  );
}
