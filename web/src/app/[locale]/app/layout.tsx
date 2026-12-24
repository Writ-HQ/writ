import { hasLocale, NextIntlClientProvider } from "next-intl";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { Toaster } from "@/components/app/toaster";
import { TrialBanner } from "@/components/app/trial-banner";
import { accountFrom } from "@/components/dashboard/account";
import { DashboardShell } from "@/components/dashboard/shell";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { unreadBadge } from "@/lib/inbox/inbox";
import { markTourSeen } from "@/lib/tour/actions";
import { switchWorkspace } from "@/lib/workspace/actions";
import { can } from "@/lib/workspace/roles";
import { workspaceContext } from "@/lib/workspace/server";
import { DEFAULT_TIME_ZONE } from "@/lib/workspace/time-zone";

type Props = { children: ReactNode; params: Promise<{ locale: string }> };

// Per user, on every request: never prerendered, never cached.
export const dynamic = "force-dynamic";

// The signed-in app: its own shell, without the landing page's navbar and
// footer. Needs sign-in (proxy.ts sends signed-out visitors to sign in,
// and this checks again). The sidebar shows the user's own account, their
// workspaces, and the sections their role in the current one can use,
// with the number of unread open conversations beside Inbox (none if it
// cannot be read: the badge is never worth an error), and Ask Writ only
// where it is on. Someone in no
// workspace yet is told how to join one on the app's home (and someone
// the API lets create one may, at /app/new-workspace); pages that need a
// workspace send them there (requireWorkspace). Times are shown on the
// workspace's clock. A banner says when the workspace's trial ends within
// a week, or has ended and left it read-only (decision 0064).
//
// Layouts do not render again on navigation between sections, so pages
// that read data must check the session and workspace themselves
// (requireWorkspace).
export default async function AppLayout({ children, params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();

  const { session, api, workspaces, current } = await workspaceContext(locale);
  const [me, inbox, ask] = await Promise.all([
    getMe(session),
    current && can(current.role, "inbox.read")
      ? callApi(() => api.GET("/v1/tenants/{tenant_id}/inbox-summary", { params: { path: { tenant_id: current.id } } }))
      : null,
    current && can(current.role, "case.read")
      ? callApi(() => api.GET("/v1/tenants/{tenant_id}/ask", { params: { path: { tenant_id: current.id }, query: { limit: 1 } } }))
      : null,
  ]);
  if (!me.ok) redirectForProblem(me.problem, session, locale);
  const account = accountFrom(me.data);
  const unread = unreadBadge(inbox?.ok ? inbox.data.unread : null);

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
          packs: current?.packs ?? [],
          sections: current?.sections ?? null,
          asks: ask?.ok ? ask.data.enabled : false,
          canCreate: me.data.can_create_workspace,
          admin: me.data.platform_admin,
        }}
        switchWorkspace={switchWorkspace}
        counts={unread ? { inbox: unread } : {}}
        // Not in a read-only or suspended workspace: the tour would point at what cannot be used.
        tour={current && !current.billing.readOnly && !current.billing.suspended ? { seen: me.data.tour_seen_at !== null, markSeen: markTourSeen } : undefined}
        banner={current && <TrialBanner billing={current.billing} timeZone={current.timeZone} canPay={can(current.role, "billing.manage")} />}
      >
        {children}
        <Toaster />
      </DashboardShell>
    </NextIntlClientProvider>
  );
}
