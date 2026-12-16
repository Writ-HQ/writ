import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { PayLink } from "@/components/public/pay-link";

// The page behind a payment link (decision 0088). The link's language is
// the one the team chose; its token is in the fragment, which the browser
// keeps to itself.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PayPage");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default function PayPage() {
  return <PayLink />;
}
