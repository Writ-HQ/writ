import { getTranslations } from "next-intl/server";
import { notFound, redirect } from "next/navigation";

import { AuthShell } from "@/components/auth/auth-shell";
import { OwnSignInForm } from "@/components/auth/own-sign-in-form";
import type { Locale } from "@/i18n/routing";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { logInPath, problemPath } from "@/lib/auth/paths";
import { validAuthRequest } from "@/lib/auth/sign-in-steps";
import { authPagesEnabled } from "@/lib/flags";

export { generateMetadata } from "../page";

type Query = Record<"authRequest" | "attempt" | "id" | "token" | "failed", string | string[] | undefined>;

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<Partial<Query>>;
};

// Where Google, Microsoft or Facebook send the visitor back, through
// Zitadel, to go on signing in (decision 0069, phase 5). The link works
// once, in the browser that started.
export default async function ProviderPage({ params, searchParams }: Props) {
  if (!authPagesEnabled) notFound();
  const locale = (await params).locale as Locale;
  const query = await searchParams;
  const one = (name: keyof Query) => {
    const value = query[name];
    return typeof value === "string" ? value : undefined;
  };
  const authRequest = one("authRequest");
  if (!validAuthRequest(authRequest)) redirect(problemPath(locale, "failed"));
  if (!ownSignInConfigured()) redirect(problemPath(locale, "not-set-up"));
  const [attempt, id, token] = [one("attempt"), one("id"), one("token")];
  if (!attempt || !id || !token) redirect(logInPath(locale, authRequest, true));

  const t = await getTranslations("Auth.login");
  return (
    <AuthShell path={`/login?authRequest=${encodeURIComponent(authRequest)}`} title={t("title")} subtitle={t("subtitle")} footer={null}>
      <OwnSignInForm authRequest={authRequest} initial={{ step: "provider" }} back={{ attempt, id, token }} />
    </AuthShell>
  );
}
