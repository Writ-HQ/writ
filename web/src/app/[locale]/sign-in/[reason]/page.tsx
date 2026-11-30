import type { Metadata } from "next";
import { useTranslations } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { AuthShell } from "@/components/auth/auth-shell";
import { SignOutForm } from "@/components/auth/sign-out-form";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import { routing, type Locale } from "@/i18n/routing";
import { isSignInProblem, signInPath, signInProblems, type SignInProblem } from "@/lib/auth/paths";
import { appHome } from "@/lib/auth/return-to";

type Props = { params: Promise<{ locale: string; reason: string }> };

// Says, in the visitor's language, why they were not let in or could not
// continue, and what they can do. The sign-in routes, proxy.ts and the app
// send people here (src/lib/auth/paths.ts lists the reasons). Shown
// whatever AUTH_PAGES_ENABLED says: the app needs it either way.

export function generateStaticParams() {
  return routing.locales.flatMap((locale) => signInProblems.map((reason) => ({ locale, reason })));
}

export const dynamicParams = false;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { reason } = await params;
  if (!isSignInProblem(reason)) return {};
  const t = await getTranslations("SignIn");
  return { title: `${t(`${reason}.title`)} — Writ`, robots: { index: false } };
}

export default async function SignInProblemPage({ params }: Props) {
  const { locale, reason } = await params;
  if (!isSignInProblem(reason)) notFound();
  return <Problem locale={locale as Locale} reason={reason} />;
}

function Problem({ locale, reason }: { locale: Locale; reason: SignInProblem }) {
  const t = useTranslations("SignIn");
  const link = (href: string, label: string, style = primaryButton) => (
    <a href={href} className={style}>
      {label}
    </a>
  );
  const signOut = (
    <SignOutForm locale={locale} className={secondaryButton}>
      {t("actions.signOut")}
    </SignOutForm>
  );

  const actions = {
    cancelled: link(signInPath({ locale }), t("actions.tryAgain")),
    failed: link(signInPath({ locale }), t("actions.tryAgain")),
    "not-set-up": (
      <Link href="/" className={primaryButton}>
        {t("actions.home")}
      </Link>
    ),
    unavailable: (
      <>
        {link(appHome(locale), t("actions.tryAgain"))}
        {signOut}
      </>
    ),
    disabled: signOut,
    rejected: (
      <>
        {link(signInPath({ locale, prompt: "login" }), t("actions.signInAgain"))}
        {signOut}
      </>
    ),
  } satisfies Record<SignInProblem, ReactNode>;

  return (
    <AuthShell
      path={`/sign-in/${reason}`}
      title={t(`${reason}.title`)}
      subtitle={t(`${reason}.body`)}
      footer={t.rich("help", {
        link: (chunks) => (
          <Link href="/contact" className="font-medium text-ink underline-offset-4 hover:underline">
            {chunks}
          </Link>
        ),
      })}
    >
      <div className="grid gap-3">{actions[reason]}</div>
    </AuthShell>
  );
}
