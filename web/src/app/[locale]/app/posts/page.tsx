import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { ReconnectNotice } from "@/components/inbox/reconnect-notice";
import { PostsView } from "@/components/posts/posts-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { needingReconnect } from "@/lib/inbox/inbox";
import { orProblem } from "@/lib/people/server";
import { filtersFrom, listQuery, postableAccounts } from "@/lib/posts/posts";
import { loadAccounts } from "@/lib/posts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("posts")} — Writ` };
}

// The workspace's posts to its Facebook Pages, a tab per state. The tab
// and the cursor ride in the URL. Nothing is published until an owner or
// admin approves it (decision 0025).
export default async function PostsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.posts");
  const title = (
    <PageTitle title={tn("nav.posts")} description={t("description")} />
  );
  if (!can(role, "post.write")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const filters = filtersFrom(await searchParams);
  const [accounts, got] = await Promise.all([
    loadAccounts(ctx),
    callApi(() =>
      ws.api.GET("/v1/tenants/{tenant_id}/social-posts", {
        params: {
          path: { tenant_id: ws.current.id },
          query: listQuery(filters),
        },
      }),
    ),
  ]);
  const page = orProblem(got, ctx);
  const canPost = postableAccounts(accounts ?? []).length > 0;
  const approver = can(role, "post.approve");

  if (!page || accounts === null) {
    return (
      <div>
        {title}
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      </div>
    );
  }

  // Nothing connected and nothing written yet: say where Pages are connected.
  if (
    !canPost &&
    page.data.length === 0 &&
    filters.status === "all" &&
    !filters.cursor
  ) {
    return (
      <div>
        {title}
        <div className="mt-6">
          <EmptyState
            title={t("noPageTitle")}
            body={
              can(role, "social.manage")
                ? t("noPageBodyManager")
                : t("noPageBody")
            }
            action={
              <Link
                href="/app/inbox"
                className={buttonStyles({ variant: "primary" })}
              >
                {t("goToInbox")}
              </Link>
            }
          />
        </div>
      </div>
    );
  }

  return (
    <div>
      {title}
      <ReconnectNotice
        accounts={needingReconnect(postableAccounts(accounts))}
        canManage={can(role, "social.manage")}
      />
      <p className="mt-4 max-w-2xl rounded-xl bg-accent-soft px-4 py-3 text-[13.5px] leading-[1.55] text-accent-deep">
        {approver ? t("approvalNoteApprover") : t("approvalNoteStaff")}
      </p>
      {!canPost && (
        <p className="mt-3 max-w-2xl text-[13.5px] text-muted">
          {t.rich("noPageInline", {
            inbox: (chunks) => (
              <Link
                href="/app/inbox"
                className="font-medium text-ink underline underline-offset-2"
              >
                {chunks}
              </Link>
            ),
          })}
        </p>
      )}
      <PostsView
        posts={page.data}
        nextCursor={page.page.next_cursor ?? null}
        filter={filters.status}
        accounts={accounts}
        canPost={canPost}
      />
    </div>
  );
}
