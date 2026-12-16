import { getFormatter, getTranslations } from "next-intl/server";

import { Link } from "@/i18n/navigation";
import { billingState, type Billing } from "@/lib/workspace/billing";

/**
 * Where the workspace stands with paying for Writ (decisions 0064 and
 * 0065): comped, on a free trial with the days left, subscribed, past due,
 * or read-only. Owners (`canPay`) go on to Settings → Billing.
 */
export async function PlanSetting({ headingId, billing, timeZone, canPay, now = new Date() }: { headingId: string; billing: Billing; timeZone: string; canPay: boolean; now?: Date }) {
  const t = await getTranslations("App.trial");
  const format = await getFormatter();
  const date = (iso: string | null) => (iso ? format.dateTime(new Date(iso), { dateStyle: "long", timeZone }) : "");
  const state = billingState(billing, now);
  let body: string;
  switch (state.kind) {
    case "comped":
      body = t("planComped");
      break;
    case "active":
      body = t("planActive");
      break;
    case "pastDue":
      body = t("planPastDue", { date: date(state.graceEndsAt) });
      break;
    case "pastDueReadOnly":
      body = t("planPastDueReadOnly");
      break;
    case "ended":
      body = t("planSubscriptionEnded");
      break;
    case "trialEnded":
      body = t("planEnded", { date: date(state.endedAt) });
      break;
    case "trial":
      body = t("planTrial", { date: date(state.endsAt), days: state.days });
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="max-w-2xl min-w-0">
        <h2 id={headingId} className="text-[16.5px] font-semibold tracking-[-0.01em]">
          {t("planTitle")}
        </h2>
        <p className="mt-0.5 text-[15px] text-muted">{body}</p>
        {state.kind === "trial" && <p className="mt-1 text-[15px] text-muted">{t("readOnlyBody")}</p>}
      </div>
      {canPay && state.kind !== "comped" && (
        <Link href="/app/settings/billing" className="press shrink-0 rounded-full bg-white px-3 py-1.5 text-[14.5px] font-medium ring-1 ring-line hover:bg-panel">
          {t("billingLink")}
        </Link>
      )}
    </div>
  );
}
