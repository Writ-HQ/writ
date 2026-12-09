import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { firstName, accountFrom } from "@/components/dashboard/account";
import { WorkspaceOverview } from "@/components/overview/workspace-overview";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { loadLists, orProblem } from "@/lib/people/server";
import { loadAccounts } from "@/lib/posts/server";
import { knownTasks, upcomingPosts, UPCOMING_POSTS } from "@/lib/today/today";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("overview")} — Writ` };
}

// The workspace's overview, from Today (decision 0016), the inbox's unread
// count, the next scheduled posts and the user's saved lists. Someone in no workspace never gets here: the layout tells
// them how to join one.
export default async function OverviewPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const readsInbox = can(ws.current.role, "inbox.read");
  const readsPosts = can(ws.current.role, "post.write");
  const [me, got, lists, inbox, scheduled, accounts] = await Promise.all([
    getMe(ws.session),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/today", { params: { path: { tenant_id: ws.current.id } } })),
    loadLists(ctx),
    readsInbox ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/inbox-summary", { params: { path: { tenant_id: ws.current.id } } })) : null,
    readsPosts
      ? callApi(() =>
          ws.api.GET("/v1/tenants/{tenant_id}/social-posts", {
            params: { path: { tenant_id: ws.current.id }, query: { status: "scheduled", order: "scheduled", limit: UPCOMING_POSTS } },
          }),
        )
      : null,
    readsPosts ? loadAccounts(ctx) : [],
  ]);
  if (!me.ok) redirectForProblem(me.problem, ws.session, locale);
  const today = orProblem(got, ctx);
  const unread = inbox && orProblem(inbox, ctx);
  const posts = scheduled && orProblem(scheduled, ctx);

  return (
    <WorkspaceOverview
      name={firstName(accountFrom(me.data))}
      workspace={ws.current}
      role={ws.current.role}
      today={today && { tasks: knownTasks(today.tasks), cases: today.cases ?? null }}
      lists={lists}
      inbox={readsInbox ? unread && { unread: unread.unread, messages: unread.messages, comments: unread.comments } : undefined}
      posts={readsPosts ? posts && upcomingPosts(posts.data, accounts ?? []) : undefined}
    />
  );
}
