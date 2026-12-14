import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { BlogHome } from "@/components/blog/blog-pages";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Blog");
  return { title: `${t("title")} | Writ`, description: t("subtitle") };
}

// The blog's posts, newest first; they are in src/content/blog.
export default async function Blog({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return (
    <>
      <AnnouncementBar />
      <Navbar />
      <BlogHome />
      <Footer />
    </>
  );
}
