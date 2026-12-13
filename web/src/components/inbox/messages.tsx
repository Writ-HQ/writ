import { useFormatter, useTranslations } from "next-intl";

import { cn } from "@/lib/cn";
import type { SocialMessage } from "@/lib/inbox/inbox";

/** A conversation's messages, oldest first: theirs on the left, the team's on the right. */
/** `zone` is the workspace's time zone; this renders on the server, outside the app's client clock. */
export function Messages({ messages, who, zone }: { messages: SocialMessage[]; who: string; zone: string }) {
  const t = useTranslations("App.inbox.messages");
  const format = useFormatter();
  if (messages.length === 0) return <p className="text-[15.5px] text-muted">{t("none")}</p>;
  return (
    <ol className="flex flex-col gap-3" aria-label={t("label")}>
      {messages.map((m) => {
        const out = m.direction === "out";
        const when = format.dateTime(new Date(m.occurred_at), { dateStyle: "medium", timeStyle: "short", timeZone: zone });
        return (
          <li key={m.id} className={cn("flex flex-col gap-1", out ? "items-end" : "items-start")}>
            <p className="text-[13.5px] text-muted">
              {out ? (m.auto_reply ? t(`autoReply.${m.auto_reply}`) : m.sent_by?.display_name ? t("byTeammate", { name: m.sent_by.display_name }) : t("byPage")) : who} · <time dateTime={m.occurred_at}>{when}</time>
            </p>
            <div
              className={cn(
                "max-w-[85%] rounded-2xl px-3.5 py-2.5 text-[16px] leading-[1.5] whitespace-pre-wrap",
                out ? "bg-ink text-white" : "bg-panel text-ink ring-1 ring-line",
                m.status === "failed" && "bg-bad/[0.06] text-ink ring-1 ring-bad/40",
              )}
            >
              {m.text ?? <span className="italic opacity-75">{m.attachments.length ? t("attachmentsOnly") : t("removed")}</span>}
              {m.text && m.attachments.length > 0 && <span className="mt-1 block text-[14px] italic opacity-75">{t("withAttachments")}</span>}
            </div>
            {out && m.status !== "sent" && (
              <p className={cn("text-[13.5px]", m.status === "failed" ? "text-bad" : "text-muted")}>
                {m.status === "failed" ? t(`failed.${m.failure ?? "unknown"}`) : t(`status.${m.status}`)}
              </p>
            )}
          </li>
        );
      })}
    </ol>
  );
}
