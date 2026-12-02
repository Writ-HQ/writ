import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { SignupForm } from "@/components/public/signup-form";

type Props = { params: Promise<{ locale: string; key: string }> };

// A tenant's signup form (decision 0023). Shared by link, never listed:
// search engines are asked to leave it out.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("SignupForm");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function SignupFormPage({ params }: Props) {
  const { key } = await params;
  return <SignupForm formKey={key} />;
}
