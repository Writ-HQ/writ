import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { AboutPage } from "@/components/about/about-page";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("About");
  return { title: `${t("metaTitle")} — Writ`, description: t("metaDescription") };
}

// About Writ: a dark page on its own, with the logo leading home and no
// site header or footer.
export default function About() {
  return <AboutPage />;
}
