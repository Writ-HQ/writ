import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { ConfirmShift } from "@/components/public/link-pages";

type Props = { searchParams: Promise<{ token?: string | string[] }> };

// The page behind the link a volunteer shift's page emails. The link's
// language is the one the person used on the page.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("ShiftConfirm");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function ConfirmShiftPage({ searchParams }: Props) {
  const { token } = await searchParams;
  return <ConfirmShift token={typeof token === "string" ? token : ""} />;
}
