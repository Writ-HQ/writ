"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { ThreadStatus } from "@/lib/inbox/inbox";

type Update = (locale: string, threadId: string, body: unknown) => Promise<ActionResult>;

/**
 * The conversation's one main action, done or open again, and its quieter
 * ones: mark unread, and (for owners and admins) delete for good.
 */
export function ThreadActions({
  threadId,
  status,
  canTriage,
  canDelete,
  update,
  remove,
}: {
  threadId: string;
  status: ThreadStatus;
  canTriage: boolean;
  canDelete: boolean;
  update: Update;
  remove: (locale: string, threadId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.inbox.thread");
  const locale = useLocale();
  const router = useRouter();
  const change = useAction(update);
  const del = useAction(remove);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {canDelete && (
        <ConfirmButton
          variant="danger-ghost"
          size="md"
          title={t("deleteTitle")}
          description={t("deleteBody")}
          confirmLabel={t("delete")}
          danger
          onConfirm={async () => {
            const r = await del.run([locale, threadId], t("deleted"));
            if (r.ok) router.push("/app/inbox");
            return r.ok;
          }}
        >
          {t("delete")}
        </ConfirmButton>
      )}
      {canTriage && (
        <>
          <Button
            variant="ghost"
            onClick={() => void change.run([locale, threadId, { unread: true }], t("markedUnread")).then((r) => r.ok && router.push("/app/inbox"))}
            pending={change.pending}
          >
            {t("markUnread")}
          </Button>
          {status === "open" ? (
            <Button variant="primary" onClick={() => void change.run([locale, threadId, { status: "done" }], t("markedDone"))} pending={change.pending}>
              {t("markDone")}
            </Button>
          ) : (
            <Button onClick={() => void change.run([locale, threadId, { status: "open" }], t("reopened"))} pending={change.pending}>
              {t("reopen")}
            </Button>
          )}
        </>
      )}
    </div>
  );
}

/** Marks an unread conversation read once it has been opened. Shows nothing. */
export function MarkRead({ threadId, unread, update }: { threadId: string; unread: boolean; update: Update }) {
  const locale = useLocale();
  const sent = useRef(false);
  useEffect(() => {
    if (!unread || sent.current) return;
    sent.current = true;
    // Quietly: if it fails, the conversation simply stays unread.
    void update(locale, threadId, { unread: false }).catch(() => undefined);
  }, [unread, threadId, locale, update]);
  return null;
}
