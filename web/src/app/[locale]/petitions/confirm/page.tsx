import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { ConfirmPetition } from "@/components/public/link-pages";

type Props = { searchParams: Promise<{ token?: string | string[] }> };

// The page behind the link a petition's page emails (job petition.link).
// The link's language is the one the person signed in.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("PetitionConfirm");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function ConfirmPetitionPage({ searchParams }: Props) {
  const { token } = await searchParams;
  return <ConfirmPetition token={typeof token === "string" ? token : ""} />;
}
