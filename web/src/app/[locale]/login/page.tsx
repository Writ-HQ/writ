import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { headers } from "next/headers";
import { notFound, redirect } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { OwnSignInForm } from "@/components/auth/own-sign-in-form";
import { primaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { callSignIn, ownSignInConfigured, type SignInRequest } from "@/lib/auth/own-sign-in";
import { problemPath, signInPath, signUpPath } from "@/lib/auth/paths";
import { validAuthRequest, visitorAddress } from "@/lib/auth/sign-in-steps";
import { authPagesEnabled } from "@/lib/flags";

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<{ authRequest?: string | string[]; providerFailed?: string | string[] }>;
};

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Auth.login");
  return { title: `${t("metaTitle")} — Writ` };
}

// Log in. The button starts the sign-in (src/app/api/auth/login), which
// goes to Zitadel. When Zitadel sends the visitor back here with an auth
// request (the web application's login UI is set to this site), Writ's
// own sign-in asks for the email, the passkey or password and the second
// step (decision 0069); one who came to create an account goes on to the
// sign-up page. Otherwise Zitadel's own page does it all.
export default async function LoginPage({ params, searchParams }: Props) {
  // Hidden while Writ takes waitlist signups (src/lib/flags.ts).
  if (!authPagesEnabled) notFound();
  const locale = (await params).locale as Locale;
  const t = await getTranslations("Auth.login");
  const query = await searchParams;
  const raw = query.authRequest;
  const authRequest = Array.isArray(raw) ? raw[0] : raw;

  const footer = (
    <>
      {t("noAccount")}{" "}
      <Link href="/signup" className="font-medium text-ink underline-offset-4 hover:underline">
        {t("signup")}
      </Link>
    </>
  );

  if (authRequest !== undefined) {
    if (!validAuthRequest(authRequest)) redirect(problemPath(locale, "failed"));
    if (!ownSignInConfigured()) redirect(problemPath(locale, "not-set-up"));
    const all = await headers();
    // A step of the sign-in renders this page again; it is not asked again
    // what the visitor came for. Without an answer the page offers to log
    // in, and the first step says what is wrong.
    let providers: SignInRequest["providers"] = [];
    if (!all.has("next-action")) {
      const request = await callSignIn<SignInRequest>("request", { auth_request_id: authRequest }, visitorAddress(all));
      if (request.ok && request.data.create) redirect(signUpPath(locale, authRequest, request.data.sign_up_open));
      if (request.ok) providers = request.data.providers;
    }
    return (
      <AuthShell path={`/login?authRequest=${encodeURIComponent(authRequest)}`} title={t("title")} subtitle={t("subtitle")} footer={footer}>
        <OwnSignInForm
          authRequest={authRequest}
          providers={providers}
          {...(query.providerFailed === undefined ? {} : { initial: { step: "email", error: "provider_failed" } })}
        />
      </AuthShell>
    );
  }

  return (
    <AuthShell path="/login" title={t("title")} subtitle={t("subtitle")} footer={footer}>
      <a href={signInPath({ locale })} className={primaryButton}>
        {t("continue")}
      </a>
      <p className="mt-4 text-[13px] leading-5 text-muted">{t("note")}</p>
    </AuthShell>
  );
}
