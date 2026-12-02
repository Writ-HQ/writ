import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { Unsubscribe } from "@/components/public/link-pages";

type Props = { searchParams: Promise<{ token?: string | string[] }> };

// The page behind a mailing's unsubscribe link (decision 0022). The link's
// language is the email's.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Unsubscribe");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function UnsubscribePage({ searchParams }: Props) {
  const { token } = await searchParams;
  return <Unsubscribe token={typeof token === "string" ? token : ""} />;
}
