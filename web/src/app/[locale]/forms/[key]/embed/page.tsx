import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { SignupForm } from "@/components/public/signup-form";

type Props = { params: Promise<{ locale: string; key: string }> };

// A signup form made to sit inside a tenant's own website, in a frame
// (decision 0045). Only this path may be framed by other sites
// (next.config.ts). Like the form's own page, it is left out of search.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("SignupForm");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function EmbeddedSignupFormPage({ params }: Props) {
  const { key } = await params;
  return <SignupForm formKey={key} embed />;
}
