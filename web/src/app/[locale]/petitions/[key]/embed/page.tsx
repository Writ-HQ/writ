import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { PetitionSign } from "@/components/public/petition-sign";

type Props = { params: Promise<{ locale: string; key: string }> };

// A petition made to sit inside a team's own website, in a frame
// (decision 0068). With signup forms' embed pages, the only paths other
// sites may frame (next.config.ts). Left out of search like the page.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PetitionSign");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function EmbeddedPetitionPage({ params }: Props) {
  const { key } = await params;
  return <PetitionSign petitionKey={key} embed />;
}
