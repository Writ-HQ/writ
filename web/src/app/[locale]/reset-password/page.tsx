import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { ResetPasswordForm } from "@/components/auth/reset-password-form";
import type { Locale } from "@/i18n/routing";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { RESET_PASSWORD_PAGE, signInPath } from "@/lib/auth/paths";
import { authPagesEnabled } from "@/lib/flags";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Auth.reset");
  return { title: `${t("title")} — Writ`, robots: { index: false, follow: false }, referrer: "no-referrer" };
}

// Not prerendered: it depends on this server's settings.
export const dynamic = "force-dynamic";

// The page a reset link opens: /<locale>/reset-password#<token>. The token
// stays in the fragment, which browsers never send to a server, and goes
// to the API only in a request's body.
export default async function ResetPasswordPage({ params }: Props) {
  if (!authPagesEnabled || !ownSignInConfigured()) notFound();
  const locale = (await params).locale as Locale;
  const t = await getTranslations("Auth.reset");
  const login = signInPath({ locale });
  return (
    <AuthShell
      path={RESET_PASSWORD_PAGE}
      title={t("title")}
      subtitle={t("subtitle")}
      footer={
        <a href={login} className="font-medium text-ink underline-offset-4 hover:underline">
          {t("backToLogin")}
        </a>
      }
    >
      <ResetPasswordForm loginHref={login} />
    </AuthShell>
  );
}
