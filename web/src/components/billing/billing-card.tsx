"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { canSubscribe, type BillingAccount, type BillingPlan } from "@/lib/billing/billing";

type Actions = {
  checkout: (locale: string, plan: BillingPlan) => Promise<ActionResult<{ url: string }>>;
  portal: (locale: string) => Promise<ActionResult<{ url: string }>>;
};

/**
 * The workspace's subscription to Writ (decision 0065): where it stands,
 * the plans to subscribe to through Stripe Checkout, and Stripe's portal
 * for the card, invoices, changing plan and cancelling. Coming back from
 * Checkout (`back`), it says Stripe is confirming: the status changes when
 * Stripe's event arrives, not before.
 */
export function BillingCard({ account, timeZone, back, actions }: { account: BillingAccount; timeZone: string; back: "done" | "cancelled" | null; actions: Actions }) {
  const t = useTranslations("App.billing");
  const format = useFormatter();
  const locale = useLocale();
  const checkout = useAction(actions.checkout);
  const portal = useAction(actions.portal);
  const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "long", timeZone });

  const go = async (run: () => Promise<ActionResult<{ url: string }>>) => {
    const result = await run();
    if (result.ok) window.location.assign(result.data.url);
  };

  const { billing, subscription } = account;
  const offered = account.plans.length > 0;
  const status = billing.status;
  let explain: string;
  switch (status) {
    case "trial":
      explain = billing.read_only || !billing.trial_ends_at ? t("explain.trialEnded") : t("explain.trial", { date: date(billing.trial_ends_at) });
      break;
    case "past_due":
      explain = billing.read_only || !billing.grace_ends_at ? t("explain.pastDueReadOnly") : t("explain.pastDue", { date: date(billing.grace_ends_at) });
      break;
    default:
      explain = t(`explain.${status}`);
  }
  const dot = status === "active" || status === "comped" ? "bg-good" : billing.read_only || status === "past_due" ? "bg-warning" : "bg-ink/25";
  return (
    <Card title={t("title")} hint={t("hint")}>
      <div className="flex flex-col gap-4 text-[14px]">
        {back === "done" && status !== "active" && <p role="status">{t("confirming")}</p>}
        {back === "cancelled" && <p role="status">{t("cancelled")}</p>}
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
        {canSubscribe(account) && (
          <div className="flex flex-wrap gap-2">
            {account.plans.map((plan) => (
              <Button key={plan} variant={plan === account.plans[0] ? "primary" : undefined} pending={checkout.pending} onClick={() => go(() => checkout.run([locale, plan]))}>
                {t(`subscribe.${plan}`)}
              </Button>
            ))}
          </div>
        )}
        {offered && account.customer && (
          <div>
            <Button pending={portal.pending} onClick={() => go(() => portal.run([locale]))}>
              {t("manage")}
            </Button>
          </div>
        )}
        {offered && <p className="text-[12.5px] leading-[1.5] text-muted">{t("stripe")}</p>}
      </div>
    </Card>
  );
}
