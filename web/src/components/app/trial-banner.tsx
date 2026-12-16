import { getFormatter, getTranslations } from "next-intl/server";

import { Link } from "@/i18n/navigation";
import { trialBanner, trialDaysOnToday, type Billing } from "@/lib/workspace/billing";

/**
 * Above every page of a workspace whose trial ends within a week, whose
 * payment failed, or that is read-only because its trial or subscription
 * ended or the payment is late past its grace (decisions 0064 and 0065).
 * Or that Writ has suspended it (decision 0077), with no link: paying
 * would not change that. Says what read-only means; owners (`canPay`) get a link to Settings →
 * Billing, and everyone else is told an owner can.
 */
export async function TrialBanner({ billing, timeZone, canPay, now = new Date() }: { billing: Billing; timeZone: string; canPay: boolean; now?: Date }) {
  const banner = trialBanner(billing, now);
  if (!banner) return null;
  const t = await getTranslations("App.trial");
  const format = await getFormatter();
  const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "long", timeZone });
  let title: string;
  let body: string;
  switch (banner.kind) {
    case "suspended":
      return (
        <div role="status" className="mb-6 rounded-[20px] bg-warning/10 px-5 py-4 text-[15px] leading-[1.55]">
          <p className="max-w-3xl">
            <span className="font-semibold">{t("suspendedTitle")}</span> <span className="text-ink/80">{t("suspendedBody")}</span>
          </p>
        </div>
      );
    case "readOnly":
      title = banner.reason === "ended" ? t("readOnlyEndedTitle") : banner.reason === "pastDue" ? t("readOnlyPastDueTitle") : t("readOnlyTitle");
      body = t("readOnlyBody");
      break;
    case "pastDue":
      title = t("pastDueTitle", { date: date(banner.graceEndsAt) });
      body = t("pastDueBody");
      break;
    default:
      title = t("endsSoonTitle", { days: banner.days, date: date(banner.endsAt) });
      body = t("endsSoonBody");
  }
  const urgent = banner.kind !== "endsSoon";
  return (
    <div
      role="status"
      className={`mb-6 flex flex-wrap items-center justify-between gap-3 rounded-[20px] px-5 py-4 text-[15px] leading-[1.55] ${urgent ? "bg-warning/10" : "bg-accent-soft"}`}
    >
      <p className="max-w-3xl min-w-0">
        <span className="font-semibold">{title}</span> <span className="text-ink/80">{body}</span>
        {!canPay && <span className="text-ink/80"> {t("askOwner")}</span>}
      </p>
      {canPay && (
        <Link href="/app/settings/billing" className="press shrink-0 rounded-full bg-white px-3 py-1.5 text-[14.5px] font-medium ring-1 ring-line hover:bg-panel">
          {banner.kind === "pastDue" || (banner.kind === "readOnly" && banner.reason === "pastDue") ? t("fixPayment") : t("choosePlan")}
        </Link>
      )}
    </div>
  );
}

/**
 * On Today, the days a trial has left before the banner takes over (the
 * plan in issue #130: days left on Today and in Settings).
 */
export async function TrialDaysLeft({ billing, now = new Date() }: { billing: Billing; now?: Date }) {
  const days = trialDaysOnToday(billing, now);
  if (days === null) return null;
  const t = await getTranslations("App.trial");
  return (
    <p className="mb-4 text-[15px] text-muted">
      {t("daysLeft", { days })}{" "}
      <Link href="/app/settings#plan" className="font-medium text-accent hover:underline">
        {t("planLink")}
      </Link>
    </p>
  );
}
