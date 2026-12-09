import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { Notice, PublicPage } from "@/components/public/public-page";

// Where Stripe's page sends someone who has paid (decision 0057). Stripe
// has the receipt; Writ records the payment from Stripe's event, so this
// page reads nothing and shows no one's details.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PaymentDone");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function PaymentThanksPage() {
  const t = await getTranslations("PaymentDone");
  return (
    <PublicPage>
      <Notice done title={t("title")} body={t("body")} />
    </PublicPage>
  );
}
