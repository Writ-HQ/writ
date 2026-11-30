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
  const t = await getTranslations("Auth.login");
  return { title: `${t("metaTitle")} — Writ` };
}

// Log in. The email, password and second step are asked for by Zitadel's
// hosted sign-in page, in the visitor's language, so Writ never sees a
// password: the button starts that (src/app/api/auth/login).
export default function LoginPage() {
  const t = useTranslations("Auth.login");
  const locale = useLocale() as Locale;
  // Hidden while Writ takes waitlist signups (src/lib/flags.ts).
  if (!authPagesEnabled) notFound();

  return (
    <AuthShell
      path="/login"
      title={t("title")}
      subtitle={t("subtitle")}
      footer={
        <>
          {t("noAccount")}{" "}
          <Link href="/signup" className="font-medium text-ink underline-offset-4 hover:underline">
            {t("signup")}
          </Link>
        </>
      }
    >
      <SocialLogin />
      <a href={signInPath({ locale })} className={primaryButton}>
        {t("continue")}
      </a>
      <p className="mt-4 text-[13px] leading-5 text-muted">{t("note")}</p>
    </AuthShell>
  );
}
