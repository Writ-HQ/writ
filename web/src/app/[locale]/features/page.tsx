import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { FeaturesPage } from "@/components/features/features-page";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Features");
  return { title: `${t("metaTitle")} — Writ`, description: t("subtitle") };
}

// Everything Writ does, on one page.
export default function Features() {
  return (
    <>
      <AnnouncementBar />
      <Navbar />
      <FeaturesPage />
      <Footer />
    </>
  );
}
