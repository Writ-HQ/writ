"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { formatCents, type Payment } from "@/lib/payments/payments";

import { PaymentLink } from "./request-payment";

type Stop = (locale: string, paymentId: string) => Promise<ActionResult<null>>;

/**
 * Payments, newest first: when, what for, how much, who paid and where it
 * stands. A link not yet paid can be copied again. Refunds happen in the
 * workspace's Helcim account; monthly payments made through Stripe before
 * Helcim show what Stripe reported (decision 0088). With stop, monthly
 * payments through Helcim can be stopped from any of their months
 * (decision 0089).
 */
export function PaymentsTable({ payments, showPerson = true, stop }: { payments: Payment[]; showPerson?: boolean; stop?: Stop }) {
  const t = useTranslations("App.payments.table");
  const ts = useTranslations("App.payments.status");
  const format = useFormatter();
  const locale = useLocale();
  if (payments.length === 0) return <p className="rounded-[20px] bg-white p-6 text-[15.5px] text-muted ring-1 ring-line">{t("empty")}</p>;
  return (
    <div className="overflow-x-auto rounded-[20px] bg-white ring-1 ring-line">
      <table className="w-full border-collapse text-left text-[15px]" aria-label={t("label")}>
        <thead className="text-[14px] text-muted">
          <tr className="border-b border-line">
            <th scope="col" className="px-4 py-3 font-medium">{t("date")}</th>
            <th scope="col" className="px-4 py-3 font-medium">{t("description")}</th>
            <th scope="col" className="px-4 py-3 text-right font-medium">{t("amount")}</th>
            {showPerson && <th scope="col" className="px-4 py-3 font-medium">{t("payer")}</th>}
            <th scope="col" className="px-4 py-3 font-medium">{t("status")}</th>
            <th scope="col" className="px-4 py-3"><span className="sr-only">{t("link")}</span></th>
          </tr>
        </thead>
        <tbody>
          {payments.map((p) => (
            <tr key={p.id} className="border-b border-line/70 last:border-0">
              <td className="px-4 py-3 whitespace-nowrap">{format.dateTime(new Date(p.paid_at ?? p.created_at), { dateStyle: "medium" })}</td>
              <td className="px-4 py-3">
                <span className="font-medium">{p.description}</span>
                <span className="block text-[14px] text-muted">
                  {t(`kind.${p.kind}`)}
                  {p.subscription_status && p.subscription_status !== "active" && <> · {t(`subscription.${p.subscription_status}`)}</>}
                </span>
              </td>
              <td className="px-4 py-3 text-right whitespace-nowrap tabular-nums">
                {formatCents(p.amount_cents, locale)}
                {p.refunded_cents > 0 && p.status !== "refunded" && (
                  <span className="block text-[14px] text-muted">{t("refunded", { amount: formatCents(p.refunded_cents, locale) })}</span>
                )}
              </td>
              {showPerson && (
                <td className="px-4 py-3">
                  {p.person_id ? (
                    <Link href={`/app/contacts/${p.person_id}`} className="underline underline-offset-2">
                      {p.payer_name ?? t("person")}
                    </Link>
                  ) : (
                    <span className="text-muted">{p.payer_name ?? t("anyone")}</span>
                  )}
                </td>
              )}
              <td className="px-4 py-3 whitespace-nowrap">{ts(p.status)}</td>
              <td className="px-4 py-3 text-right">
                {p.status === "open" && p.checkout_url && <PaymentLink url={p.checkout_url} compact />}
                {stop && p.subscription_stoppable && <StopMonthly paymentId={p.id} stop={stop} />}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Stops monthly payments, after asking: they can't be started again. */
function StopMonthly({ paymentId, stop }: { paymentId: string; stop: Stop }) {
  const t = useTranslations("App.payments.table");
  const locale = useLocale();
  const run = useAction(stop);
  return (
    <ConfirmButton
      variant="danger-ghost"
      title={t("stopTitle")}
      description={t("stopBody")}
      confirmLabel={t("stopConfirm")}
      danger
      disabled={run.pending}
      onConfirm={async () => (await run.run([locale, paymentId], t("stopped"), { conflict: t("notStoppable") })).ok}
    >
      {t("stop")}
    </ConfirmButton>
  );
}
