import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { headers } from "next/headers";
import { notFound, redirect } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { SignUpForm } from "@/components/auth/sign-up-form";
import { primaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { callSignIn, ownSignInConfigured, type SignInRequest } from "@/lib/auth/own-sign-in";
import { problemPath, signInPath } from "@/lib/auth/paths";
import { validAuthRequest, visitorAddress } from "@/lib/auth/sign-in-steps";
import { authPagesEnabled } from "@/lib/flags";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Auth.signup");
  return { title: `${t("metaTitle")} — Writ` };
}

const linkStyle = "font-medium text-ink underline underline-offset-4";

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<{ authRequest?: string | string[]; closed?: string | string[] }>;
};

// Create an account. The button goes to Zitadel (src/app/api/auth/login
// with screen=signup), which shows its registration form, or sends the
// visitor to the log-in page and from there back here with an auth
// request: Writ's own sign-up (decision 0069, phase 4).
export default async function SignupPage({ params, searchParams }: Props) {
  // Hidden while Writ takes waitlist signups (src/lib/flags.ts).
  if (!authPagesEnabled) notFound();
  const locale = (await params).locale as Locale;
  const t = await getTranslations("Auth.signup");
  const query = await searchParams;
  const authRequest = Array.isArray(query.authRequest) ? query.authRequest[0] : query.authRequest;
  let providers: SignInRequest["providers"] = [];
  if (authRequest !== undefined) {
    if (!validAuthRequest(authRequest)) redirect(problemPath(locale, "failed"));
    if (!ownSignInConfigured()) redirect(problemPath(locale, "not-set-up"));
    const all = await headers();
    // Asked once: a step of the sign-up renders this page again.
    if (query.closed === undefined && !all.has("next-action")) {
      const request = await callSignIn<SignInRequest>("request", { auth_request_id: authRequest }, visitorAddress(all));
      if (request.ok) providers = request.data.providers;
    }
  }

  return (
    <AuthShell
      path={authRequest === undefined ? "/signup" : `/signup?authRequest=${encodeURIComponent(authRequest)}${query.closed === undefined ? "" : "&closed="}`}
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
      {authRequest === undefined ? (
        <>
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
        </>
      ) : query.closed === undefined ? (
        <SignUpForm authRequest={authRequest} providers={providers} />
      ) : (
        <p role="status" data-sign-up-closed className="text-[15px]">
          {(await getTranslations("Auth.signUp"))("errors.closed")}
        </p>
      )}
    </AuthShell>
  );
}
