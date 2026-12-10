"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { BillingAccount, BillingPlan } from "@/lib/billing/billing";
import { billingState, toBilling } from "@/lib/workspace/billing";

type Actions = {
  checkout: (locale: string, plan: BillingPlan) => Promise<ActionResult<{ url: string }>>;
  portal: (locale: string) => Promise<ActionResult<{ url: string }>>;
};

/**
 * The workspace's subscription to Writ (decision 0065): where it stands,
 * the plans to subscribe to through Stripe Checkout, and Stripe's portal
 * for the card, invoices, changing plan and cancelling. Returned from
 * Checkout (`returnedFrom`), it says Stripe is confirming: the status
 * changes when Stripe's event arrives, not before. Whether plans can be
 * chosen is the API's to say (`can_subscribe`).
 */
export function BillingCard({
  account,
  timeZone,
  returnedFrom,
  actions,
}: {
  account: BillingAccount;
  timeZone: string;
  returnedFrom: "done" | "cancelled" | null;
  actions: Actions;
}) {
  const t = useTranslations("App.billing");
  const format = useFormatter();
  const locale = useLocale();
  const checkout = useAction(actions.checkout);
  const portal = useAction(actions.portal);
  const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "long", timeZone });

  const goToStripe = async (run: () => Promise<ActionResult<{ url: string }>>) => {
    const result = await run();
    if (result.ok) window.location.assign(result.data.url);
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
  return (
    <Card title={t("title")} hint={t("hint")}>
      <div className="flex flex-col gap-4 text-[14px]">
        {returnedFrom === "done" && status !== "active" && <p role="status">{t("confirming")}</p>}
        {returnedFrom === "cancelled" && <p role="status">{t("cancelled")}</p>}
        <p className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${dot}`} aria-hidden />
          <span className="font-medium">{t(`status.${status}`)}</span>
        </p>
        <p className="text-muted">{explain}</p>
        {subscription && subscription.status !== "ended" && subscription.status !== "pending" && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[13.5px]">
            <dt className="text-muted">{t("plan")}</dt>
            <dd>{subscription.plan ? t(`plans.${subscription.plan}`) : t("planOther")}</dd>
            {subscription.current_period_end && (
              <>
                <dt className="text-muted">{subscription.cancel_at_period_end ? t("endsOn") : t("renewsOn")}</dt>
                <dd>{date(subscription.current_period_end)}</dd>
              </>
            )}
          </dl>
        )}
        {!offered && status !== "comped" && (
          <p className="text-[13.5px]">
            {t("notOffered")}{" "}
            <Link href="/contact" className="font-medium underline underline-offset-2">
              {t("contact")}
            </Link>
          </p>
        )}
        {account.can_subscribe && (
          <div className="flex flex-wrap gap-2">
            {account.plans.map((plan) => (
              <Button key={plan} variant={plan === account.plans[0] ? "primary" : undefined} pending={checkout.pending} onClick={() => goToStripe(() => checkout.run([locale, plan]))}>
                {t(`subscribe.${plan}`)}
              </Button>
            ))}
          </div>
        )}
        {offered && account.customer && (
          <div>
            <Button pending={portal.pending} onClick={() => goToStripe(() => portal.run([locale]))}>
              {t("manage")}
            </Button>
          </div>
        )}
        {offered && <p className="text-[12.5px] leading-[1.5] text-muted">{t("stripe")}</p>}
      </div>
    </Card>
  );
}
