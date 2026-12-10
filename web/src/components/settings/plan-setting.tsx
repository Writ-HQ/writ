import { getFormatter, getTranslations } from "next-intl/server";

import { Link } from "@/i18n/navigation";
import { trialDaysLeft, type Billing } from "@/lib/workspace/billing";

/**
 * Where the workspace stands with paying for Writ (decision 0064): comped,
 * on a free trial with the days left, or read-only since the trial ended.
 */
export async function PlanSetting({ headingId, billing, timeZone, now = new Date() }: { headingId: string; billing: Billing; timeZone: string; now?: Date }) {
  const t = await getTranslations("App.trial");
  const format = await getFormatter();
  const end = billing.trialEndsAt ? format.dateTime(new Date(billing.trialEndsAt), { dateStyle: "long", timeZone }) : "";
  const days = billing.trialEndsAt ? trialDaysLeft(billing.trialEndsAt, now) : 0;
  const ended = billing.readOnly || (billing.status === "trial" && days === 0);
  const body = billing.status === "comped" ? t("planComped") : ended ? t("planEnded", { date: end }) : t("planTrial", { date: end, days });
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="max-w-2xl min-w-0">
        <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
          {t("planTitle")}
        </h2>
        <p className="mt-0.5 text-[13.5px] text-muted">{body}</p>
        {billing.status === "trial" && <p className="mt-1 text-[13.5px] text-muted">{t("readOnlyBody")}</p>}
      </div>
      {billing.status === "trial" && (
        <Link href="/contact" className="shrink-0 rounded-full bg-white px-3 py-1.5 text-[13px] font-medium ring-1 ring-line hover:bg-panel">
          {t("contact")}
        </Link>
      )}
    </div>
  );
}
