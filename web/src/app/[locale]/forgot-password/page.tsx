import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { ForgotPasswordForm } from "@/components/auth/forgot-password-form";
import type { Locale } from "@/i18n/routing";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { FORGOT_PASSWORD_PAGE, signInPath } from "@/lib/auth/paths";
import { authPagesEnabled } from "@/lib/flags";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Auth.forgot");
  return { title: `${t("title")} — Writ`, robots: { index: false, follow: false }, referrer: "no-referrer" };
}

// Not prerendered: it depends on this server's settings.
export const dynamic = "force-dynamic";

// Asks for an email with a link to choose a new password (decision 0069,
// phase 3).
export default async function ForgotPasswordPage({ params }: Props) {
  if (!authPagesEnabled || !ownSignInConfigured()) notFound();
  const locale = (await params).locale as Locale;
  const t = await getTranslations("Auth.forgot");
  const login = signInPath({ locale });
  return (
    <AuthShell
      path={FORGOT_PASSWORD_PAGE}
      title={t("title")}
      subtitle={t("subtitle")}
      footer={
        <a href={login} className="font-medium text-ink underline-offset-4 hover:underline">
          {t("backToLogin")}
        </a>
      }
    >
      <ForgotPasswordForm />
    </AuthShell>
  );
}
