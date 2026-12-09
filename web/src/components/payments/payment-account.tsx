"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useEffect, useRef } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Card } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { PaymentAccount } from "@/lib/payments/payments";

type Actions = {
  start: (locale: string) => Promise<ActionResult<{ url: string }>>;
  refresh: (locale: string) => Promise<ActionResult<PaymentAccount>>;
  disconnect: (locale: string) => Promise<ActionResult>;
};

/**
 * The workspace's Stripe account (decision 0057): connect it, finish
 * setting it up on Stripe's pages, or disconnect it. Owners act; others
 * see where it stands. Coming back from Stripe (`back`), the page asks
 * Stripe how it stands now.
 */
export function PaymentAccountCard({ account, canManage, back, actions }: { account: PaymentAccount; canManage: boolean; back: "return" | "refresh" | null; actions: Actions }) {
  const t = useTranslations("App.payments.account");
  const format = useFormatter();
  const locale = useLocale();
  const start = useAction(actions.start);
  const refresh = useAction(actions.refresh);
  const disconnect = useAction(actions.disconnect);
  const asked = useRef(false);

  useEffect(() => {
    if (back !== "return" || !canManage || asked.current) return;
    asked.current = true;
    void refresh.run([locale]);
  }, [back, canManage, locale, refresh]);

  const goToStripe = async () => {
    const result = await start.run([locale]);
    if (result.ok) window.location.assign(result.data.url);
  };

  const status = account.status;
  return (
    <Card title={t("title")} hint={t("hint")}>
      <div className="flex flex-col gap-4 text-[14px]">
        <p role="status" className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${status === "active" ? "bg-good" : status === "onboarding" ? "bg-warning" : "bg-ink/25"}`} aria-hidden />
          <span className="font-medium">{t(`status.${status}`)}</span>
        </p>
        <p className="text-muted">{t(`explain.${status}`)}</p>
        {back === "refresh" && status !== "active" && <p className="text-[13.5px]">{t("expired")}</p>}
        {account.connected_at && (
          <p className="text-[12.5px] text-muted">{t("connectedAt", { when: format.dateTime(new Date(account.connected_at), { dateStyle: "medium" }) })}</p>
        )}
        {canManage ? (
          <div className="flex flex-wrap gap-2">
            {status !== "active" && (
              <Button variant="primary" pending={start.pending} onClick={goToStripe}>
                {status === "not_connected" ? t("connect") : t("continue")}
              </Button>
            )}
            {status !== "not_connected" && (
              <Button pending={refresh.pending} onClick={() => void refresh.run([locale], t("refreshed"))}>
                {t("refresh")}
              </Button>
            )}
            {status !== "not_connected" && (
              <ConfirmButton
                variant="danger-ghost"
                size="md"
                title={t("disconnectTitle")}
                description={t("disconnectBody")}
                confirmLabel={t("disconnect")}
                danger
                onConfirm={async () => (await disconnect.run([locale], t("disconnected"))).ok}
              >
                {t("disconnect")}
              </ConfirmButton>
            )}
          </div>
        ) : (
          <p className="text-[13.5px] text-muted">{t("askOwner")}</p>
        )}
        <p className="text-[12.5px] leading-[1.5] text-muted">{t("stripe")}</p>
      </div>
    </Card>
  );
}
