import type { Metadata } from "next";
import { useLocale, useTranslations } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { SocialLogin } from "@/components/auth/fields";
import { primaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { signInPath } from "@/lib/auth/paths";
import { authPagesEnabled } from "@/lib/flags";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Auth.signup");
  return { title: `${t("metaTitle")} — Writ` };
}

const linkStyle = "font-medium text-ink underline underline-offset-4";

// Create an account. Zitadel's registration form asks for the details and
// sets the password and second step; the button opens it
// (src/app/api/auth/login with screen=signup).
export default function SignupPage() {
  const t = useTranslations("Auth.signup");
  const locale = useLocale() as Locale;
  // Hidden while Writ takes waitlist signups (src/lib/flags.ts).
  if (!authPagesEnabled) notFound();

  return (
    <AuthShell
      path="/signup"
      title={t("title")}
      subtitle={t("subtitle")}
      footer={
        <>
          {t("hasAccount")}{" "}
          <Link href="/login" className="font-medium text-ink underline-offset-4 hover:underline">
            {t("login")}
          </Link>
        </>
      }
    >
      <SocialLogin />
      <a href={signInPath({ locale, screen: "signup" })} className={primaryButton}>
        {t("continue")}
      </a>
      <p className="mt-4 text-[13px] leading-5 text-muted">{t("note")}</p>
      <p className="mt-3 text-[13px] leading-5 text-muted">
        {t.rich("terms", {
          terms: (chunks) => (
            <Link href="/terms" className={linkStyle}>
              {chunks}
            </Link>
          ),
          privacy: (chunks) => (
            <Link href="/privacy" className={linkStyle}>
              {chunks}
            </Link>
          ),
        })}
      </p>
    </AuthShell>
  );
}
