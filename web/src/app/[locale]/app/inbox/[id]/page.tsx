import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { RefreshWhile } from "@/components/app/refresh-while";
import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Comments } from "@/components/inbox/comments";
import { LinkPerson } from "@/components/inbox/link-person";
import { Messages } from "@/components/inbox/messages";
import { AccountLabel } from "@/components/inbox/platform";
import { ReconnectNotice } from "@/components/inbox/reconnect-notice";
import { ReplyBox } from "@/components/inbox/reply-box";
import { MarkRead, ThreadActions } from "@/components/inbox/thread-actions";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import {
  anyCommentInFlight,
  anyInFlight,
  commentsInReadingOrder,
  inReadingOrder,
  threadName,
  threadNeedsReconnect,
  toThreadRow,
} from "@/lib/inbox/inbox";
import { loadAccounts } from "@/lib/inbox/server";
import { pageHref } from "@/lib/paging";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "../../contacts/actions";
import { deleteThread, moderateComment, reply, replyToComment, updateThread } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }>; searchParams: Promise<{ after?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  // The person's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.inbox.thread");
  return { title: `${t("metaTitle")} — Writ` };
}

// One conversation: its messages, the reply box with Meta's 24-hour rule,
// done or open, and who it is with among the workspace's people. Or one
// person's comments on a post (decision 0035), each answered in public,
// hidden or deleted.
export default async function ThreadPage({ params, searchParams }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.inbox");
  if (!can(role, "inbox.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { after } = await searchParams;
  const cursor = typeof after === "string" && after.length <= 500 ? after : null;
  const path = { tenant_id: ws.current.id, thread_id: id };
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-threads/{thread_id}", { params: { path } }));
  if (!got.ok && got.status === 404) notFound();
  const thread = orProblem(got, ctx);
  if (!thread) throw new Error("inbox: conversation could not be loaded");

  const isComments = thread.kind === "comments";
  const query = { limit: 50, ...(cursor ? { cursor } : {}) };
  const [accounts, messages, comments] = await Promise.all([
    loadAccounts(ctx),
    isComments ? null : callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-threads/{thread_id}/messages", { params: { path, query } })),
    isComments ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-threads/{thread_id}/comments", { params: { path, query } })) : null,
  ]);
  const row = toThreadRow(thread);
  const account = accounts?.find((a) => a.id === thread.account_id);
  const who = threadName(row) ?? t(`someoneOn.${row.platform}`);
  const list = messages?.ok ? inReadingOrder(messages.data.data) : null;
  const commentList = comments?.ok ? commentsInReadingOrder(comments.data.data) : null;
  const older = messages?.ok ? (messages.data.page.next_cursor ?? null) : comments?.ok ? (comments.data.page.next_cursor ?? null) : null;
  const self = `/app/inbox/${id}`;
  const canReply = can(role, "inbox.reply");
  // Meta stopped accepting the account's token: say so where replies are written.
  const reconnect = threadNeedsReconnect(accounts, thread.account_id);
  const now = new Date().toISOString();

  return (
    <div>
      <MarkRead threadId={id} unread={thread.unread && canReply} update={updateThread} />
      <RefreshWhile active={(list !== null && anyInFlight(list)) || (commentList !== null && anyCommentInFlight(commentList))} />
      <Link href="/app/inbox" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("thread.back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-2 text-[14.5px] text-muted">
            <AccountLabel platform={row.platform} name={row.accountName} />
            {isComments && <span className="rounded-full bg-ink/[0.05] px-2 py-0.5 text-[13.5px] font-medium text-ink/60">{t("commentBadge")}</span>}
            <span className={thread.status === "open" ? "rounded-full bg-accent-soft px-2 py-0.5 text-[13.5px] font-medium text-accent-deep" : "rounded-full bg-ink/[0.05] px-2 py-0.5 text-[13.5px] font-medium text-ink/60"}>
              {t(`statusOnly.${thread.status}`)}
            </span>
          </p>
          <h1 className="mt-1 text-[24px] font-semibold tracking-[-0.02em]">{who}</h1>
          {isComments && row.postUrl && (
            <a href={row.postUrl} target="_blank" rel="noopener noreferrer" className="mt-1 inline-block text-[14.5px] text-muted underline hover:text-ink">
              {t("comments.viewPost")}
            </a>
          )}
        </div>
        <ThreadActions threadId={id} status={thread.status} canTriage={canReply} canDelete={can(role, "social.manage")} update={updateThread} remove={deleteThread} />
      </div>

      <div className="mt-8 grid items-start gap-5 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Card title={isComments ? t("comments.title") : t("messages.title")}>
          {cursor && (
            <Link href={self} className={buttonStyles({ size: "sm", variant: "ghost", className: "mb-3 self-center" })}>
              {t("messages.latest")}
            </Link>
          )}
          {older && (
            <Link href={pageHref(self, new URLSearchParams(), older)} className={buttonStyles({ size: "sm", className: "mb-4 self-center" })}>
              {t("messages.earlier")}
            </Link>
          )}
          {isComments ? (
            commentList === null ? (
              <p className="text-[15.5px] text-bad">{t("comments.loadError")}</p>
            ) : (
              <>
                {canReply && <ReconnectNotice accounts={reconnect} canManage={can(role, "social.manage")} className="mb-4" />}
                <Comments
                  threadId={id}
                  comments={commentList}
                  who={who}
                  zone={ws.current.timeZone}
                  platform={row.platform}
                  canReply={canReply}
                  canDelete={can(role, "social.manage")}
                  disconnected={account?.status === "disconnected"}
                  reply={replyToComment}
                  moderate={moderateComment}
                />
              </>
            )
          ) : list === null ? (
            <p className="text-[15.5px] text-bad">{t("messages.loadError")}</p>
          ) : (
            <Messages messages={list} who={who} zone={ws.current.timeZone} />
          )}
          {canReply && !cursor && !isComments && (
            <div className="mt-6 border-t border-line pt-5">
              <ReconnectNotice accounts={reconnect} canManage={can(role, "social.manage")} className="mb-4" />
              <ReplyBox threadId={id} replyUntil={thread.reply_until} now={now} disconnected={account?.status === "disconnected"} send={reply} />
            </div>
          )}
        </Card>
        <Card title={t("link.title")} hint={t("link.cardHint")}>
          <LinkPerson
            threadId={id}
            person={row.person}
            canLink={canReply}
            canSearch={can(role, "person.read")}
            canOpenCase={can(role, "case.write") && can(role, "person.read")}
            search={searchPeople}
            update={updateThread}
          />
        </Card>
      </div>
    </div>
  );
}
