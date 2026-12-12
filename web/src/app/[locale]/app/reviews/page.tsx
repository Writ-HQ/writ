import { hasLocale } from "next-intl";
import { notFound, redirect } from "next/navigation";

import { routing } from "@/i18n/routing";

type Props = { params: Promise<{ locale: string }> };

// Mailing reviews moved into the admin panel (decision 0075).
export default async function OldReviewsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  redirect(`/${locale}/app/admin/reviews`);
}
