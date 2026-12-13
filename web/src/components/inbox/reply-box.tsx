"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { canReplyNow, MAX_REPLY, replyWindow, timeLeft } from "@/lib/inbox/inbox";

/**
 * The reply box, with Meta's 24-hour rule said before anyone types: how
 * long replies stay open, or that they have closed. The API refuses a late
 * reply anyway (reply_window_closed), worded from App.errors.
 */
export function ReplyBox({
  threadId,
  replyUntil,
  now,
  disconnected,
  send,
}: {
  threadId: string;
  replyUntil: string | null;
  /** The server's time when the page was made. */
  now: string;
  /** The account was disconnected: Writ can no longer send from it. */
  disconnected: boolean;
  send: (locale: string, threadId: string, text: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.inbox.reply");
  const format = useFormatter();
  const locale = useLocale();
  const { run, pending } = useAction(send);
  const [text, setText] = useState("");
  const win = replyWindow(replyUntil, new Date(now));
  const open = canReplyNow(win) && !disconnected;

  let notice: { tone: "plain" | "warn" | "bad"; text: string };
  if (disconnected) notice = { tone: "bad", text: t("disconnected") };
  else if (win.state === "never") notice = { tone: "plain", text: t("never") };
  else if (win.state === "closed") notice = { tone: "bad", text: t("closed", { date: format.dateTime(win.until, { dateStyle: "medium", timeStyle: "short" }) }) };
  else {
    const left = timeLeft(win.msLeft);
    notice = {
      tone: win.state === "closing" ? "warn" : "plain",
      text: t("open", { hours: left.hours, minutes: left.minutes, time: format.dateTime(win.until, { dateStyle: "medium", timeStyle: "short" }) }),
    };
  }

  return (
    <div className="flex flex-col gap-2 text-[15.5px]">
      <p
        role="status"
        className={cn(
          "rounded-xl px-3.5 py-2.5 leading-[1.5]",
          notice.tone === "plain" && "bg-panel text-ink/75",
          notice.tone === "warn" && "bg-warning/10 text-warning",
          notice.tone === "bad" && "bg-bad/[0.06] text-bad",
        )}
      >
        {notice.text}
      </p>
      {open && (
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!text.trim()) return;
            void run([locale, threadId, text], t("queued")).then((r) => r.ok && setText(""));
          }}
        >
          <Textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            maxLength={MAX_REPLY}
            rows={4}
            placeholder={t("placeholder")}
            aria-label={t("label")}
            className="text-[15.5px]"
          />
          <div className="flex items-center justify-between gap-3">
            <p className="text-[14px] text-muted tabular-nums">{t("count", { count: text.length, max: MAX_REPLY })}</p>
            <Button type="submit" variant="primary" pending={pending} disabled={!text.trim()}>
              {t("send")}
            </Button>
          </div>
        </form>
      )}
    </div>
  );
}
