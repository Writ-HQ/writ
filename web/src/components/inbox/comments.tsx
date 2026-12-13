"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { commentActions, MAX_REPLY, type SocialComment, type SocialPlatform } from "@/lib/inbox/inbox";

type Reply = (locale: string, threadId: string, commentId: string, text: string) => Promise<ActionResult>;
type Moderate = (locale: string, threadId: string, commentId: string, action: string) => Promise<ActionResult>;

/**
 * One person's comments on one post, oldest first, with the Page's public
 * replies (decision 0035). Each of the person's comments can be answered
 * in public, hidden or shown again, and (owners and admins) deleted.
 * `zone` is the workspace's time zone.
 */
export function Comments({
  threadId,
  comments,
  who,
  zone,
  platform,
  canReply,
  canDelete,
  disconnected,
  reply,
  moderate,
}: {
  threadId: string;
  comments: SocialComment[];
  who: string;
  zone: string;
  platform: SocialPlatform;
  canReply: boolean;
  canDelete: boolean;
  /** The account was disconnected: nothing can be sent or changed through it. */
  disconnected: boolean;
  reply: Reply;
  moderate: Moderate;
}) {
  const t = useTranslations("App.inbox.comments");
  const [answering, setAnswering] = useState<string | null>(null);
  if (comments.length === 0) return <p className="text-[15.5px] text-muted">{t("none")}</p>;
  return (
    <div className="flex flex-col gap-3">
      {disconnected && canReply && <p className="rounded-xl bg-bad/[0.06] px-3.5 py-2.5 text-[15.5px] leading-[1.5] text-bad">{t("disconnected")}</p>}
      <ol className="flex flex-col gap-3" aria-label={t("label")}>
        {comments.map((c) => (
          <li key={c.id} className={cn("flex flex-col gap-1", c.direction === "out" ? "items-end" : "items-start")}>
            <CommentItem
              comment={c}
              who={who}
              zone={zone}
              threadId={threadId}
              actions={commentActions(c, platform, { canReply, canDelete, disconnected })}
              onReply={() => setAnswering(answering === c.id ? null : c.id)}
              moderate={moderate}
            />
            {answering === c.id && (
              <PublicReply threadId={threadId} commentId={c.id} send={reply} onDone={() => setAnswering(null)} />
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

function CommentItem({
  comment: c,
  who,
  zone,
  threadId,
  actions,
  onReply,
  moderate,
}: {
  comment: SocialComment;
  who: string;
  zone: string;
  threadId: string;
  actions: ReturnType<typeof commentActions>;
  onReply: () => void;
  moderate: Moderate;
}) {
  const t = useTranslations("App.inbox.comments");
  const format = useFormatter();
  const locale = useLocale();
  const mod = useAction(moderate);
  const out = c.direction === "out";
  const when = format.dateTime(new Date(c.occurred_at), { dateStyle: "medium", timeStyle: "short", timeZone: zone });
  const author = out ? (c.sent_by?.display_name ? t("byTeammate", { name: c.sent_by.display_name }) : t("byPage")) : who;
  return (
    <>
      <p className="text-[13.5px] text-muted">
        {author} · <time dateTime={c.occurred_at}>{when}</time>
        {c.edited_at && c.removed_at == null && <> · {t("edited")}</>}
      </p>
      <div
        className={cn(
          "max-w-[85%] rounded-2xl px-3.5 py-2.5 text-[16px] leading-[1.5] whitespace-pre-wrap",
          out ? "bg-ink text-white" : "bg-panel text-ink ring-1 ring-line",
          c.hidden && "opacity-60",
          c.status === "failed" && "bg-bad/[0.06] text-ink ring-1 ring-bad/40",
        )}
      >
        {c.removed_at != null ? (
          <span className="italic opacity-75">{t("removed")}</span>
        ) : (
          (c.text ?? <span className="italic opacity-75">{t("noText")}</span>)
        )}
      </div>
      {c.hidden && c.removed_at == null && <p className="text-[13.5px] text-muted">{t("hidden")}</p>}
      {c.moderation && <p className="text-[13.5px] text-muted">{t(`pending.${c.moderation}`)}</p>}
      {c.moderation_failure && <p className="text-[13.5px] text-bad">{t(`moderationFailed.${c.moderation_failure}`)}</p>}
      {out && c.status !== "sent" && (
        <p className={cn("text-[13.5px]", c.status === "failed" ? "text-bad" : "text-muted")}>
          {c.status === "failed" ? t(`failed.${c.failure ?? "unknown"}`) : t(`status.${c.status === "sending" ? "sending" : "queued"}`)}
        </p>
      )}
      {(actions.reply || actions.hide || actions.unhide || actions.delete) && (
        <div className="flex flex-wrap items-center gap-1">
          {actions.reply && (
            <Button variant="ghost" size="sm" onClick={onReply}>
              {t("reply")}
            </Button>
          )}
          {actions.hide && (
            <Button variant="ghost" size="sm" pending={mod.pending} onClick={() => void mod.run([locale, threadId, c.id, "hide"], t("hideAsked"))}>
              {t("hide")}
            </Button>
          )}
          {actions.unhide && (
            <Button variant="ghost" size="sm" pending={mod.pending} onClick={() => void mod.run([locale, threadId, c.id, "unhide"], t("unhideAsked"))}>
              {t("unhide")}
            </Button>
          )}
          {actions.delete && (
            <ConfirmButton
              variant="danger-ghost"
              size="sm"
              title={t("deleteTitle")}
              description={t("deleteBody")}
              confirmLabel={t("delete")}
              danger
              onConfirm={async () => (await mod.run([locale, threadId, c.id, "delete"], t("deleteAsked"))).ok}
            >
              {t("delete")}
            </ConfirmButton>
          )}
        </div>
      )}
    </>
  );
}

/** The reply box for one comment, marked clearly as public. */
function PublicReply({ threadId, commentId, send, onDone }: { threadId: string; commentId: string; send: Reply; onDone: () => void }) {
  const t = useTranslations("App.inbox.publicReply");
  const locale = useLocale();
  const { run, pending } = useAction(send);
  const [text, setText] = useState("");
  return (
    <form
      className="flex w-full max-w-[85%] flex-col gap-2 text-[15.5px]"
      onSubmit={(e) => {
        e.preventDefault();
        if (!text.trim()) return;
        void run([locale, threadId, commentId, text], t("queued")).then((r) => {
          if (r.ok) {
            setText("");
            onDone();
          }
        });
      }}
    >
      <p role="note" className="rounded-xl bg-warning/10 px-3.5 py-2.5 leading-[1.5] text-warning">
        {t("warning")}
      </p>
      <Textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        maxLength={MAX_REPLY}
        rows={3}
        placeholder={t("placeholder")}
        aria-label={t("label")}
        className="text-[15.5px]"
      />
      <div className="flex items-center justify-between gap-3">
        <p className="text-[14px] text-muted tabular-nums">{t("count", { count: text.length, max: MAX_REPLY })}</p>
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" onClick={onDone}>
            {t("cancel")}
          </Button>
          <Button type="submit" variant="primary" pending={pending} disabled={!text.trim()}>
            {t("send")}
          </Button>
        </div>
      </div>
    </form>
  );
}
