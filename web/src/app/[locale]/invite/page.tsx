import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { AcceptInvitation } from "@/components/app/accept-invitation";
import { AuthShell } from "@/components/auth/auth-shell";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { getSession } from "@/lib/auth/server";
import { signInPath } from "@/lib/auth/paths";

import { acceptInvitation, previewInvitation } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.invite");
  return { title: `${t("title")} — Writ`, robots: { index: false, follow: false }, referrer: "no-referrer" };
}

// Per visitor: never prerendered.
export const dynamic = "force-dynamic";

// The page an invitation link opens: /<locale>/invite#<token>. The token
// stays in the fragment, which browsers never send to a server; the page
// keeps it for the tab while the invitee signs in, and sends it to the API
// only in a request body (decision 0010).
export default async function InvitePage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const t = await getTranslations("App.invite");
  const session = await getSession();
  const me = session ? await getMe(session) : null;
  const email = me?.ok ? me.data.email : null;

  return (
    <AuthShell path="/invite" title={t("title")} subtitle={t("subtitle")} footer={t("footer")}>
      <AcceptInvitation
        signedIn={session !== null}
        email={email}
        signInHref={signInPath({ locale, returnTo: `/${locale}/invite` })}
        signUpHref={signInPath({ locale, returnTo: `/${locale}/invite`, screen: "signup" })}
        preview={previewInvitation}
        accept={acceptInvitation}
      />
    </AuthShell>
  );
}
