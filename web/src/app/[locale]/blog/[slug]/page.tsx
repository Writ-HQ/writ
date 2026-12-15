import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { notFound } from "next/navigation";

import { BlogPost } from "@/components/blog/blog-pages";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { POST_SLUGS, posts } from "@/content/blog/posts";
import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string; slug: string }> };

export function generateStaticParams() {
  return POST_SLUGS.map((slug) => ({ slug }));
}

export const dynamicParams = false;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { locale, slug } = await params;
  const post = posts.find((p) => p.slug === slug);
  if (!post || !hasLocale(routing.locales, locale)) return {};
  return { title: `${post[locale].title} | Writ`, description: post[locale].description };
}

export default async function BlogPostPage({ params }: Props) {
  const { locale, slug } = await params;
  const post = posts.find((p) => p.slug === slug);
  if (!post || !hasLocale(routing.locales, locale)) notFound();
  return (
    <>
      <AnnouncementBar />
      <Navbar />
      <BlogPost post={post} />
      <Footer />
    </>
  );
}
