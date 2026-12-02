import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { ConfirmSignup } from "@/components/public/link-pages";

type Props = { searchParams: Promise<{ token?: string | string[] }> };

// The page behind a signup form's confirmation link. The link's language
// is the one the person used on the form.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("SignupConfirm");
  return { title: t("metaTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function ConfirmSignupPage({ searchParams }: Props) {
  const { token } = await searchParams;
  return <ConfirmSignup token={typeof token === "string" ? token : ""} />;
}
