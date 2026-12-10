import { getFormatter, getTranslations } from "next-intl/server";

import { Link } from "@/i18n/navigation";
import { trialBanner, trialDaysOnToday, type Billing } from "@/lib/workspace/billing";

/**
 * Above every page of a workspace whose trial ends within a week, or has
 * ended and left it read-only (decision 0064). Says what read-only means
 * and how to keep going. Billing in the app replaces the contact link
 * (issue #130).
 */
export async function TrialBanner({ billing, timeZone, now = new Date() }: { billing: Billing; timeZone: string; now?: Date }) {
  const banner = trialBanner(billing, now);
  if (!banner) return null;
  const t = await getTranslations("App.trial");
  const format = await getFormatter();
  const readOnly = banner.kind === "readOnly";
  return (
    <div
      role="status"
      className={`mb-6 flex flex-wrap items-center justify-between gap-3 rounded-[20px] px-5 py-4 text-[13.5px] leading-[1.55] ${readOnly ? "bg-warning/10" : "bg-accent-soft"}`}
    >
      <p className="max-w-3xl min-w-0">
        <span className="font-semibold">
          {readOnly
            ? t("readOnlyTitle")
            : t("endsSoonTitle", { days: banner.days, date: format.dateTime(new Date(banner.endsAt), { dateStyle: "long", timeZone }) })}
        </span>{" "}
        <span className="text-ink/80">{readOnly ? t("readOnlyBody") : t("endsSoonBody")}</span>
      </p>
      <Link href="/contact" className="shrink-0 rounded-full bg-white px-3 py-1.5 text-[13px] font-medium ring-1 ring-line hover:bg-panel">
        {t("contact")}
      </Link>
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
    <p className="mb-4 text-[13.5px] text-muted">
      {t("daysLeft", { days })}{" "}
      <Link href="/app/settings#plan" className="font-medium text-accent hover:underline">
        {t("planLink")}
      </Link>
    </p>
  );
}
