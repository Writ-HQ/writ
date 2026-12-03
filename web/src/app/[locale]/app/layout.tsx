import { hasLocale, NextIntlClientProvider } from "next-intl";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { NoWorkspace } from "@/components/app/no-workspace";
import { Toaster } from "@/components/app/toaster";
import { accountFrom } from "@/components/dashboard/account";
import { DashboardShell } from "@/components/dashboard/shell";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { switchWorkspace } from "@/lib/workspace/actions";
import { workspaceContext } from "@/lib/workspace/server";
import { DEFAULT_TIME_ZONE } from "@/lib/workspace/time-zone";

type Props = { children: ReactNode; params: Promise<{ locale: string }> };

// Per user, on every request: never prerendered, never cached.
export const dynamic = "force-dynamic";

// The signed-in app: its own shell, without the landing page's navbar and
// footer. Needs sign-in (proxy.ts sends signed-out visitors to sign in,
// and this checks again). The sidebar shows the user's own account, their
// workspaces, and the sections their role in the current one can use.
// Someone in no workspace yet is told how to join one. Times are shown on
// the workspace's clock.
//
// Layouts do not render again on navigation between sections, so pages
// that read data must check the session and workspace themselves
// (requireWorkspace).
export default async function AppLayout({ children, params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();

  const { session, workspaces, current } = await workspaceContext(locale);
  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);
  const account = accountFrom(me.data);

  // Client components below show times on the workspace's clock (its time
  // zone); server pages pass ws.current.timeZone to the formatter themselves.
  return (
    <NextIntlClientProvider timeZone={current?.timeZone ?? DEFAULT_TIME_ZONE}>
      <DashboardShell
        account={account}
        signOut
        workspace={{
          list: workspaces.map(({ id, name }) => ({ id, name })),
          current: current?.id ?? null,
          role: current?.role ?? null,
        }}
        switchWorkspace={switchWorkspace}
      >
        {current ? children : <NoWorkspace email={me.data.email ?? null} />}
        <Toaster />
      </DashboardShell>
    </NextIntlClientProvider>
  );
}
