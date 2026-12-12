import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { ConfirmEvent } from "@/components/public/link-pages";

type Props = { searchParams: Promise<{ token?: string | string[] }> };

// The page behind the link an event's page emails. The link's language is
// the one the person used on the page.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("EventConfirm");
  return {
    title: t("metaTitle"),
    robots: { index: false, follow: false },
    referrer: "no-referrer",
  };
}

export default async function ConfirmEventPage({ searchParams }: Props) {
  const { token } = await searchParams;
  return <ConfirmEvent token={typeof token === "string" ? token : ""} />;
}
