import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { PetitionSign } from "@/components/public/petition-sign";

type Props = { params: Promise<{ locale: string; key: string }> };

// A petition's public page (decision 0068). Shared by link, never listed:
// search engines are asked to leave it out.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PetitionSign");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function PetitionSignPage({ params }: Props) {
  const { key } = await params;
  return <PetitionSign petitionKey={key} />;
}
