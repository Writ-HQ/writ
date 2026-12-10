import { getFormatter, getTranslations } from "next-intl/server";

import { Link } from "@/i18n/navigation";
import { trialDaysLeft, type Billing } from "@/lib/workspace/billing";

/**
 * Where the workspace stands with paying for Writ (decisions 0064 and
 * 0065): comped, on a free trial with the days left, subscribed, past due,
 * or read-only. Owners (`canPay`) go on to Settings → Billing.
 */
export async function PlanSetting({ headingId, billing, timeZone, canPay, now = new Date() }: { headingId: string; billing: Billing; timeZone: string; canPay: boolean; now?: Date }) {
  const t = await getTranslations("App.trial");
  const format = await getFormatter();
  const date = (iso: string | null) => (iso ? format.dateTime(new Date(iso), { dateStyle: "long", timeZone }) : "");
  let body: string;
  switch (billing.status) {
    case "comped":
      body = t("planComped");
      break;
    case "active":
      body = t("planActive");
      break;
    case "past_due":
      body = billing.readOnly ? t("planPastDueReadOnly") : t("planPastDue", { date: date(billing.graceEndsAt) });
      break;
    case "ended":
      body = t("planSubscriptionEnded");
      break;
    default:
      body = billing.readOnly
        ? t("planEnded", { date: date(billing.trialEndsAt) })
        : t("planTrial", { date: date(billing.trialEndsAt), days: billing.trialEndsAt ? trialDaysLeft(billing.trialEndsAt, now) : 0 });
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="max-w-2xl min-w-0">
        <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
          {t("planTitle")}
        </h2>
        <p className="mt-0.5 text-[13.5px] text-muted">{body}</p>
        {billing.status === "trial" && <p className="mt-1 text-[13.5px] text-muted">{t("readOnlyBody")}</p>}
      </div>
      {canPay && billing.status !== "comped" && (
        <Link href="/app/settings/billing" className="shrink-0 rounded-full bg-white px-3 py-1.5 text-[13px] font-medium ring-1 ring-line hover:bg-panel">
          {t("billingLink")}
        </Link>
      )}
    </div>
  );
}
