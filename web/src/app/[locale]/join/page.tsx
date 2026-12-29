import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { JoinWrit } from "@/components/app/join-writ";
import { AuthShell } from "@/components/auth/auth-shell";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { signInPath } from "@/lib/auth/paths";
import { getSession } from "@/lib/auth/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.join");
  return { title: `${t("title")} | Writ`, robots: { index: false, follow: false }, referrer: "no-referrer" };
}

// Per visitor: never prerendered.
export const dynamic = "force-dynamic";

// The page an invitation to Writ opens: /<locale>/join#<token> (decision
// 0105). The token stays in the fragment and this tab's storage, where the
// sign-up page finds it. There is nothing to accept: once signed in with
// the address invited, the person goes on to set up their workspace.
export default async function JoinPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const t = await getTranslations("App.join");
  const session = await getSession();
  const me = session ? await getMe(session) : null;
  const returnTo = `/${locale}/app/new-workspace`;
  return (
    <AuthShell path="/join" title={t("title")} subtitle={t("subtitle")} footer={t("footer")}>
      <JoinWrit
        signedIn={me?.ok ? { email: me.data.email, canCreate: me.data.can_create_workspace } : null}
        signInHref={signInPath({ locale, returnTo })}
        signUpHref={signInPath({ locale, returnTo, screen: "signup" })}
      />
    </AuthShell>
  );
}
