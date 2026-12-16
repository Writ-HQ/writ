"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Card } from "@/components/dashboard/kit";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { BillingAccount, BillingCheckout, BillingPlan } from "@/lib/billing/billing";
import { openHelcimPay } from "@/lib/billing/helcim-pay";
import { billingState, toBilling } from "@/lib/workspace/billing";

type Actions = {
  checkout: (locale: string, plan: BillingPlan) => Promise<ActionResult<BillingCheckout>>;
  card: (locale: string) => Promise<ActionResult<BillingCheckout>>;
  finish: (locale: string, checkoutId: string, transactionId: string) => Promise<ActionResult<BillingAccount>>;
  switchPlan: (locale: string, plan: BillingPlan) => Promise<ActionResult<BillingAccount>>;
  cancel: (locale: string) => Promise<ActionResult<BillingAccount>>;
};

// Helcim's card brand codes; anything else shows as Helcim gives it.
const BRANDS: Record<string, string> = { VI: "Visa", MC: "Mastercard", AX: "American Express", AMEX: "American Express", DI: "Discover" };

/**
 * The workspace's subscription to Writ (decision 0087): where it stands,
 * the card Writ charges, and the plans. Subscribing and changing the card
 * open Helcim's card form over the page (HelcimPay.js); the API reads the
 * result back from Helcim before acting on it. With the stand-in there is
 * no form: a dialog finishes the check at once. Switching plan and
 * cancelling ask first. Whether plans can be chosen is the API's to say
 * (`can_subscribe`).
 */
export function BillingCard({ account: initial, timeZone, actions }: { account: BillingAccount; timeZone: string; actions: Actions }) {
  const t = useTranslations("App.billing");
  const format = useFormatter();
  const locale = useLocale();
  const router = useRouter();
  const [account, setAccount] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [standIn, setStandIn] = useState<{ checkout: BillingCheckout; success: string } | null>(null);
  const checkout = useAction(actions.checkout);
  const card = useAction(actions.card);
  const finish = useAction(actions.finish);
  const switchPlan = useAction(actions.switchPlan);
  const cancel = useAction(actions.cancel);
  const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "long", timeZone });

  const settled = (next: BillingAccount, success: string) => {
    setAccount(next);
    toast.success(success);
    // The layout's trial banner and Settings read billing too.
    router.refresh();
  };

  const finishCheck = async (c: BillingCheckout, transactionId: string, success: string) => {
    const result = await finish.run([locale, c.checkout_id, transactionId], undefined, { checkout_failed: t("declined") });
    if (result.ok) settled(result.data, success);
    return result.ok;
  };

  // Starts a card check and shows Helcim's form for it.
  const checkCard = async (start: () => Promise<ActionResult<BillingCheckout>>, success: string) => {
    setBusy(true);
    try {
      const started = await start();
      if (!started.ok) return;
      const c = started.data;
      if (c.stand_in) {
        setStandIn({ checkout: c, success });
        return;
      }
      let result;
      try {
        result = await openHelcimPay(c.checkout_token);
      } catch {
        toast.error(t("formError"));
        return;
      }
      if (result.kind === "success") await finishCheck(c, result.transactionId, success);
      else if (result.kind === "declined") toast.error(t("declined"));
    } finally {
      setBusy(false);
    }
  };

  const { subscription } = account;
  const billing = toBilling(account.billing);
  const offered = account.plans.length > 0;
  const status = billing.status;
  const state = billingState(billing, new Date());
  let explain: string;
  switch (state.kind) {
    case "trial":
      explain = t("explain.trial", { date: date(state.endsAt) });
      break;
    case "trialEnded":
      explain = t("explain.trialEnded");
      break;
    case "pastDue":
      explain = t("explain.pastDue", { date: date(state.graceEndsAt) });
      break;
    case "pastDueReadOnly":
      explain = t("explain.pastDueReadOnly");
      break;
    default:
      explain = t(`explain.${state.kind}`);
  }
  const dot = state.kind === "active" || state.kind === "comped" ? "bg-good" : state.kind === "trial" ? "bg-ink/25" : "bg-warning";
  const live = subscription !== null && (subscription.status === "active" || subscription.status === "past_due");
  const renewing = live && subscription.status === "active" && !subscription.cancel_at_period_end;
  const otherPlans = renewing ? account.plans.filter((p) => p !== subscription.plan) : [];
  const brand = account.card ? (BRANDS[account.card.brand.toUpperCase()] ?? account.card.brand) : "";

  return (
    <Card title={t("title")} hint={t("hint")}>
      <div className="flex flex-col gap-4 text-[15.5px]">
        <p className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${dot}`} aria-hidden />
          <span className="font-medium">{t(`status.${status}`)}</span>
        </p>
        <p className="text-muted">{explain}</p>
        {(live || account.card) && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[15px]">
            {live && (
              <>
                <dt className="text-muted">{t("plan")}</dt>
                <dd>{subscription.plan ? t(`plans.${subscription.plan}`) : t("planOther")}</dd>
                {subscription.current_period_end && (
                  <>
                    <dt className="text-muted">{subscription.cancel_at_period_end ? t("endsOn") : t("nextPayment")}</dt>
                    <dd>{date(subscription.current_period_end)}</dd>
                  </>
                )}
              </>
            )}
            {account.card && (
              <>
                <dt className="text-muted">{t("card")}</dt>
                <dd>{t("cardEnding", { brand, last4: account.card.last4 })}</dd>
              </>
            )}
          </dl>
        )}
        {!offered && status !== "comped" && (
          <p className="text-[15px]">
            {t("notOffered")}{" "}
            <Link href="/contact" className="font-medium underline underline-offset-2">
              {t("contact")}
            </Link>
          </p>
        )}
        {account.can_subscribe && (
          <div className="flex flex-wrap gap-2">
            {account.plans.map((plan) => (
              <Button
                key={plan}
                variant={plan === account.plans[0] ? "primary" : undefined}
                pending={busy || checkout.pending || finish.pending}
                onClick={() => checkCard(() => checkout.run([locale, plan]), t("subscribed"))}
              >
                {t(`subscribe.${plan}`)}
              </Button>
            ))}
          </div>
        )}
        {offered && (live || account.card) && (
          <div className="flex flex-wrap gap-2">
            {live && account.card && (
              <Button
                variant={subscription.status === "past_due" ? "primary" : undefined}
                pending={busy || card.pending || finish.pending}
                onClick={() => checkCard(() => card.run([locale]), t("cardChanged"))}
              >
                {t("changeCard")}
              </Button>
            )}
            {otherPlans.map((plan) => (
              <ConfirmButton
                key={plan}
                size="md"
                disabled={busy}
                title={t(`switchTitle.${plan}`)}
                description={subscription?.current_period_end ? t("switchBody", { date: date(subscription.current_period_end) }) : t("switchBodyNoDate")}
                confirmLabel={t(`switchTo.${plan}`)}
                onConfirm={async () => {
                  const result = await switchPlan.run([locale, plan]);
                  if (result.ok) settled(result.data, t("switched"));
                  return result.ok;
                }}
              >
                {t(`switchTo.${plan}`)}
              </ConfirmButton>
            ))}
            {renewing && (
              <ConfirmButton
                size="md"
                variant="danger-ghost"
                danger
                disabled={busy}
                title={t("cancelTitle")}
                description={subscription.current_period_end ? t("cancelBody", { date: date(subscription.current_period_end) }) : t("cancelBodyNoDate")}
                confirmLabel={t("cancelConfirm")}
                onConfirm={async () => {
                  const result = await cancel.run([locale]);
                  if (result.ok) settled(result.data, t("cancelledDone"));
                  return result.ok;
                }}
              >
                {t("cancel")}
              </ConfirmButton>
            )}
          </div>
        )}
        {offered && <p className="text-[14px] leading-normal text-muted">{t("helcim")}</p>}
      </div>
      <Dialog open={standIn !== null} onOpenChange={(open) => !open && !finish.pending && setStandIn(null)} title={t("standInTitle")} description={t("standInBody")}>
        <div className="flex justify-end gap-2">
          <Button disabled={finish.pending} onClick={() => setStandIn(null)}>
            {t("standInClose")}
          </Button>
          <Button
            variant="primary"
            pending={finish.pending}
            onClick={async () => {
              if (!standIn) return;
              if (await finishCheck(standIn.checkout, standIn.checkout.checkout_token, standIn.success)) setStandIn(null);
            }}
          >
            {t("standInFinish")}
          </Button>
        </div>
      </Dialog>
    </Card>
  );
}
