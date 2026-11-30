import { hasLocale } from "next-intl";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { accountFrom } from "@/components/dashboard/account";
import { DashboardShell } from "@/components/dashboard/shell";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { redirectForProblem, requireSession } from "@/lib/auth/server";

type Props = { children: ReactNode; params: Promise<{ locale: string }> };

// Per user, on every request: never prerendered, never cached.
export const dynamic = "force-dynamic";

// The signed-in app: its own shell, without the landing page's navbar and
// footer. Needs sign-in (proxy.ts sends signed-out visitors to sign in,
// and this checks again). The account in the sidebar is the user's own,
// from the API; everything else shown is still fictional.
//
// Layouts do not render again on navigation between sections, so pages
// that read data must call requireSession themselves.
export default async function AppLayout({ children, params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();

  const session = await requireSession(locale);
  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);

  return (
    <DashboardShell account={accountFrom(me.data)} signOut>
      {children}
    </DashboardShell>
  );
}
