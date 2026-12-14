import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { notFound } from "next/navigation";

import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { UseCasePage } from "@/components/use-cases/use-case-page";
import { USE_CASE_SLUGS, useCases, type UseCaseSlug } from "@/content/use-cases";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string; slug: string }> };

const isUseCase = (s: string): s is UseCaseSlug => (USE_CASE_SLUGS as readonly string[]).includes(s);

export function generateStaticParams() {
  return USE_CASE_SLUGS.map((slug) => ({ slug }));
}

export const dynamicParams = false;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { locale, slug } = await params;
  if (!isUseCase(slug) || !hasLocale(routing.locales, locale)) return {};
  const text = useCases[slug][locale];
  return { title: `${text.badge} | Writ`, description: text.sub };
}

// A use-case page: the site's header and footer around one kind of
// organisation's page.
export default async function UseCase({ params }: Props) {
  const { locale, slug } = await params;
  if (!isUseCase(slug) || !hasLocale(routing.locales, locale)) notFound();
  return (
    <>
      <AnnouncementBar />
      <Navbar />
      <main>
        <UseCasePage slug={slug} />
      </main>
      <Footer />
    </>
  );
}
