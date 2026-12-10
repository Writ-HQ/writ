import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { ShiftSignup } from "@/components/public/shift-signup";

type Props = { params: Promise<{ locale: string; key: string }> };

// A public volunteer shift's page (decision 0063). Shared by link, never
// listed: search engines are asked to leave it out.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("ShiftSignup");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function ShiftSignupPage({ params }: Props) {
  const { key } = await params;
  return <ShiftSignup shiftKey={key} />;
}
