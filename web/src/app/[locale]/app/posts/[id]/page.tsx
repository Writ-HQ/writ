import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { buttonStyles } from "@/components/app/button";
import { RefreshWhile } from "@/components/app/refresh-while";
import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { ApprovePost, DeletePost, RejectPost, SubmitPost } from "@/components/posts/post-actions";
import { PlatformMark, PostStateBadge } from "@/components/posts/status";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { cn } from "@/lib/cn";
import { orProblem } from "@/lib/people/server";
import { pictureSrc } from "@/lib/posts/pictures";
import { approveBlocker, canApprove, canDelete, canEdit, canReject, canSubmit, stateOf } from "@/lib/posts/posts";
import { loadAccounts } from "@/lib/posts/server";
import { postTimeFormat } from "@/lib/posts/time";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { approvePost, deletePost, rejectPost, submitPost } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The post's words stay out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.post");
  return { title: `${t("metaTitle")} — Writ` };
}

/** The moment the page is drawn, for deciding what can still be approved. */
const rightNow = () => new Date();

// One post: what it says, where and when it goes, who wrote and approved
// it, and the one step it is waiting for.
export default async function PostPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.post");
  const tp = await getTranslations("App.posts");
  if (!can(role, "post.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [got, accounts] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-posts/{post_id}", { params: { path: { tenant_id: ws.current.id, post_id: id } } })),
    loadAccounts(ctx),
  ]);
  if (!got.ok && got.status === 404) notFound();
  const post = orProblem(got, ctx);
  if (!post) throw new Error("post: could not be loaded");

  const format = await getFormatter();
  const now = rightNow();
  const when = (iso: string) => format.dateTime(new Date(iso), postTimeFormat(ws.current.timeZone));
  const who = (p: { display_name: string } | null) => (p ? p.display_name || t("formerMember") : "—");
  const account = accounts?.find((a) => a.id === post.account_id);
  const page = account?.name ?? tp("unknownPage");
  const state = stateOf(post);
  const approver = can(role, "post.approve");
  const blocker = approveBlocker(post, account, now);
  const at = post.scheduled_for ? when(post.scheduled_for) : null;
  // Published soon: look again until it has gone.
  const soon = post.status === "publishing" || (post.status === "scheduled" && (!post.scheduled_for || Date.parse(post.scheduled_for) <= now.getTime() + 60_000));

  const status: { tone: "plain" | "warn" | "good" | "bad"; body: ReactNode } = (() => {
    switch (state) {
      case "sent_back":
        return {
          tone: "warn",
          body: (
            <>
              <span className="font-medium">
                {post.sent_back_by && post.sent_back_at ? t("status.sentBackBy", { who: who(post.sent_back_by), when: when(post.sent_back_at) }) : t("status.sentBack")}
              </span>{" "}
              “{post.review_note}”
              <span className="mt-1 block">{t("status.sentBackNext")}</span>
            </>
          ),
        };
      case "draft":
        return { tone: "plain", body: approver ? t("status.draftApprover") : t("status.draft") };
      case "pending":
        return {
          tone: "warn",
          body: post.submitted_at ? t("status.pending", { who: who(post.submitted_by), when: when(post.submitted_at) }) : t("status.pendingPlain"),
        };
      case "scheduled":
        return { tone: "plain", body: at ? t("status.scheduledAt", { page, when: at }) : t("status.scheduledNow", { page }) };
      case "publishing":
        return { tone: "plain", body: t("status.publishing", { page }) };
      case "published":
        return { tone: "good", body: post.published_at ? t("status.published", { page, when: when(post.published_at) }) : tp("state.published") };
      case "failed":
        return { tone: "bad", body: t(`status.failed.${post.failure ?? "unknown"}`) };
    }
  })();

  const mainAction = (() => {
    if (approver && canApprove(post) && !blocker) return <ApprovePost postId={id} page={page} when={at} approve={approvePost} />;
    if (!approver && canSubmit(post)) return <SubmitPost postId={id} submit={submitPost} />;
    return null;
  })();

  return (
    <div>
      <RefreshWhile active={soon} everyMs={5000} />
      <Link href="/app/posts" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-2 text-[13px] text-muted">
            <PlatformMark platform={post.platform} />
            <span>{page}</span>
            {account?.status === "disconnected" && <span className="text-bad">· {tp("disconnected")}</span>}
            <PostStateBadge state={state} />
          </p>
          <h1 className="mt-1 text-[24px] font-semibold tracking-[-0.02em]">{t("title", { page })}</h1>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {canDelete(post) && <DeletePost postId={id} published={post.status === "published"} remove={deletePost} />}
          {canEdit(post) && (
            <Link href={`/app/posts/${id}/edit`} className={buttonStyles({ variant: "secondary" })}>
              {t("edit")}
            </Link>
          )}
          {approver && canReject(post) && <RejectPost postId={id} reject={rejectPost} />}
          {mainAction}
        </div>
      </div>

      <p
        role="status"
        className={cn(
          "mt-6 max-w-3xl rounded-xl px-4 py-3 text-[13.5px] leading-[1.55]",
          status.tone === "warn" && "bg-warning/10 text-warning",
          status.tone === "good" && "bg-good/10 text-good",
          status.tone === "bad" && "bg-bad/10 text-bad",
          status.tone === "plain" && "bg-panel text-ink/80",
        )}
      >
        {status.body}
      </p>
      {approver && canApprove(post) && blocker && (
        <p className="mt-3 max-w-3xl rounded-xl bg-bad/10 px-4 py-3 text-[13.5px] leading-[1.55] text-bad">
          {blocker === "past" ? t("blocked.past") : t("blocked.disconnected")}
        </p>
      )}
      {!approver && canSubmit(post) && <p className="mt-3 max-w-3xl text-[13px] text-muted">{t("submitHint")}</p>}

      <div className="mt-6 grid items-start gap-5 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        <Card title={t("words")}>
          <p className="text-[14.5px] leading-[1.6] break-words whitespace-pre-line">{post.text}</p>
          {post.link && (
            <a href={post.link} target="_blank" rel="noopener noreferrer nofollow" className="mt-3 block truncate text-[13.5px] text-accent underline-offset-2 hover:underline">
              {post.link}
            </a>
          )}
          {post.pictures.length > 0 && (
            <ol className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-3" aria-label={t("pictures")}>
              {post.pictures.map((p, i) => (
                <li key={p.media_id} className="flex flex-col gap-1">
                  {/* eslint-disable-next-line @next/next/no-img-element -- a short-lived link to the workspace's own file, not an optimisable asset */}
                  <img
                    src={pictureSrc(locale, p.media_id)}
                    alt={p.alt_text ?? t("pictureNumber", { n: i + 1 })}
                    width={p.width}
                    height={p.height}
                    className="aspect-square w-full rounded-lg bg-panel object-cover"
                  />
                  <p className={cn("text-[12px] leading-[1.45]", p.alt_text ? "text-muted" : "text-warning")}>{p.alt_text ?? t("noAlt")}</p>
                </li>
              ))}
            </ol>
          )}
        </Card>
        <Card title={t("details")}>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-[13.5px]">
            <dt className="text-muted">{t("page")}</dt>
            <dd>{page}</dd>
            <dt className="text-muted">{t("when")}</dt>
            <dd>{at ?? t("whenApproved")}</dd>
            <dt className="text-muted">{t("writtenBy")}</dt>
            <dd>{t("byOn", { who: who(post.created_by), when: when(post.created_at) })}</dd>
            {post.submitted_at && (
              <>
                <dt className="text-muted">{t("submittedBy")}</dt>
                <dd>{t("byOn", { who: who(post.submitted_by), when: when(post.submitted_at) })}</dd>
              </>
            )}
            {post.approved_at && (
              <>
                <dt className="text-muted">{t("approvedBy")}</dt>
                <dd>{t("byOn", { who: who(post.approved_by), when: when(post.approved_at) })}</dd>
              </>
            )}
            {post.published_at && (
              <>
                <dt className="text-muted">{t("publishedAt")}</dt>
                <dd>{when(post.published_at)}</dd>
              </>
            )}
          </dl>
          <p className="mt-4 text-[12.5px] text-muted">{t("zoneNote")}</p>
        </Card>
      </div>
    </div>
  );
}
