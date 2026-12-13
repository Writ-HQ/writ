"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  historyNote,
  type MetaConnect,
  type SocialAccount,
} from "@/lib/inbox/inbox";

import { PlatformMark } from "./platform";

/** The workspace's Pages and Instagram accounts; owners and admins connect and disconnect them. */
export function AccountsList({
  accounts,
  canManage,
  disconnect,
}: {
  accounts: SocialAccount[];
  canManage: boolean;
  disconnect: (locale: string, accountId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.inbox.accounts");
  const format = useFormatter();
  const locale = useLocale();
  const { run } = useAction(disconnect);
  if (accounts.length === 0)
    return <p className="text-[15.5px] text-muted">{t("none")}</p>;
  return (
    <ul role="list" className="flex flex-col divide-y divide-line text-[15.5px]">
      {accounts.map((a) => (
        <li key={a.id} className="flex flex-wrap items-center gap-3 py-3">
          <PlatformMark platform={a.platform} className="size-5" />
          <span className="min-w-0 flex-1">
            <span className="block font-medium">{a.name}</span>
            <span className="block text-[14px] text-muted">
              {a.status === "connected"
                ? t("connectedOn", {
                    kind: t(`kinds.${a.platform}`),
                    date: format.dateTime(new Date(a.connected_at), {
                      dateStyle: "medium",
                    }),
                  })
                : t("disconnectedOn", {
                    kind: t(`kinds.${a.platform}`),
                    date: format.dateTime(
                      new Date(a.disconnected_at ?? a.updated_at),
                      { dateStyle: "medium" },
                    ),
                  })}
            </span>
            {a.status === "connected" && a.needs_reconnect_since && (
              <span className="mt-1 block text-[14px] font-medium text-warning">
                {t(canManage ? "needsReconnect" : "needsReconnectStaff", {
                  date: format.dateTime(new Date(a.needs_reconnect_since), {
                    dateStyle: "medium",
                  }),
                })}
              </span>
            )}
            <HistoryLine account={a} canManage={canManage} />
          </span>
          {a.status === "connected" && canManage && (
            <ConfirmButton
              variant="danger-ghost"
              title={t("disconnectTitle", { name: a.name })}
              description={t("disconnectBody")}
              confirmLabel={t("disconnect")}
              danger
              onConfirm={async () =>
                (await run([locale, a.id], t("disconnected"))).ok
              }
            >
              {t("disconnect")}
            </ConfirmButton>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Where the import of a Page's earlier Messenger conversations is (decision 0039). */
function HistoryLine({
  account,
  canManage,
}: {
  account: SocialAccount;
  canManage: boolean;
}) {
  const t = useTranslations("App.inbox.accounts.history");
  const note = historyNote(account, canManage);
  if (!note) return null;
  return (
    <span className="mt-1 block text-[14px] text-muted">
      {note.key === "done"
        ? t("done", {
            conversations: note.conversations,
            messages: note.messages,
          })
        : t(note.key)}
    </span>
  );
}

/**
 * Connecting: "Continue with Facebook" goes to Meta, which sends the person
 * back to the finishing page. Not set up, it says so instead of offering a
 * button that cannot work.
 */
export function ConnectAccounts({
  mode,
  start,
}: {
  mode: MetaConnect["mode"];
  start: (locale: string) => Promise<ActionResult<{ url: string }>>;
}) {
  const t = useTranslations("App.inbox.connect");
  const locale = useLocale();
  const { run, pending } = useAction(start);
  if (mode === "off") {
    return (
      <div className="rounded-xl bg-panel px-4 py-3.5 text-[15.5px] leading-[1.55]">
        <p className="font-medium">{t("offTitle")}</p>
        <p className="mt-1 text-muted">{t("offBody")}</p>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3 text-[15.5px] leading-[1.55]">
      <p className="text-muted">{t("how")}</p>
      <ul className="list-disc pl-5 text-muted">
        <li>{t("howPages")}</li>
        <li>{t("howOne")}</li>
      </ul>
      {mode === "stand-in" && (
        <p className="rounded-xl bg-warning/10 px-3.5 py-2.5 text-warning">
          {t("standIn")}
        </p>
      )}
      <div>
        <Button
          variant="primary"
          pending={pending}
          onClick={() =>
            void run([locale]).then((r) => {
              if (r.ok) window.location.assign(r.data.url);
            })
          }
        >
          {t("start")}
        </Button>
      </div>
    </div>
  );
}
