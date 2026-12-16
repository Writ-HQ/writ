import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { EmptyState, LoadError } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { SignInMethods } from "@/components/settings/sign-in-methods";
import { SignOutEverywhere } from "@/components/settings/sign-out-everywhere";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { apiFor } from "@/lib/api/server";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { redirectForProblem, requireSession } from "@/lib/auth/server";

import { changeSignInMethods, signOutEverywhere } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.signInMethods");
  return { title: `${t("title")} | Writ` };
}

// How the signed-in person signs in: their passkeys, authenticator app
// and security keys (decision 0069, phase 2b). Theirs alone, whatever
// workspace they are in and whatever their role.
export default async function SignInMethodsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const here = `/${locale}/app/settings/sign-in`;
  const session = await requireSession(locale, here);
  const t = await getTranslations("App.signInMethods");
  const api = ownSignInConfigured() ? apiFor(session) : undefined;
  const methods = api ? await callApi(() => api.GET("/v1/me/sign-in-methods")) : null;
  if (methods && !methods.ok && methods.problem !== "failed" && methods.problem !== "unavailable") {
    redirectForProblem(methods.problem, session, locale, here);
  }
  const notSetUp = !methods || (!methods.ok && methods.code === "provider_not_configured");

  return (
    <div>
      <Link href="/app/settings" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} />
      </div>
      <div className="mt-6">
        {notSetUp ? (
          <EmptyState title={t("notSetUp")} body={t("notSetUpBody")} />
        ) : !methods.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <div className="space-y-4">
            <SignInMethods methods={methods.data} change={changeSignInMethods} />
            <SignOutEverywhere end={signOutEverywhere} />
          </div>
        )}
      </div>
    </div>
  );
}
