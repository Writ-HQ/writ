import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { Notice, PublicPage } from "@/components/public/public-page";

// Where Stripe's page sends someone who went back without paying
// (decision 0057). Nothing was charged; the link still works until it
// expires.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PaymentCancelled");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function PaymentCancelledPage() {
  const t = await getTranslations("PaymentCancelled");
  return (
    <PublicPage>
      <Notice title={t("title")} body={t("body")} />
    </PublicPage>
  );
}
