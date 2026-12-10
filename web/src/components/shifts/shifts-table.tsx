"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { placesLeft, shiftTimes, shiftTitle, type Shift, type SignupStatus } from "@/lib/shifts/shifts";

/** A place's status as a small pill. */
export function SignupPill({ status }: { status: SignupStatus }) {
  const t = useTranslations("App.shifts.status");
  const tone: Record<SignupStatus, string> = {
    confirmed: "bg-accent-soft text-accent-deep",
    attended: "bg-good/10 text-good",
    no_show: "bg-bad/10 text-bad",
    cancelled: "bg-panel text-muted",
  };
  return <span className={cn("inline-flex h-[22px] items-center rounded-full px-2 text-[12px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}

/** A shift's day and times on the workspace's clock. */
export function useShiftTimes(zone: string) {
  const format = useFormatter();
  return (s: { starts_at: string; ends_at: string }) => shiftTimes(format, s, zone);
}

/** Shifts: what, when, where and how many places are taken. Each opens its own page. */
export function ShiftsTable({ shifts, timeZone }: { shifts: Shift[]; timeZone: string }) {
  const t = useTranslations("App.shifts.table");
  const locale = useLocale();
  const times = useShiftTimes(timeZone);
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-left text-[13.5px]" aria-label={t("label")}>
        <thead className="text-[12.5px] text-muted">
          <tr className="border-b border-line">
            <th scope="col" className="py-2 pr-4 font-medium">{t("shift")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("when")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("place")}</th>
            <th scope="col" className="py-2 font-medium">{t("places")}</th>
          </tr>
        </thead>
        <tbody>
          {shifts.map((s) => (
            <tr key={s.id} className="border-b border-line/70 last:border-0">
              <td className="py-2.5 pr-4">
                <Link href={`/app/shifts/${s.id}`} className="font-medium underline-offset-2 hover:underline">
                  {shiftTitle(s, locale)}
                </Link>
                {s.public && <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[12px] text-muted">{t("public")}</span>}
              </td>
              <td className="py-2.5 pr-4 whitespace-nowrap text-ink/80">{times(s)}</td>
              <td className="max-w-[16rem] truncate py-2.5 pr-4 text-ink/80">{s.place || "—"}</td>
              <td className="py-2.5 whitespace-nowrap tabular-nums">
                {t("taken", { taken: s.taken, spots: s.spots })}
                {placesLeft(s) === 0 && <span className="ml-2 text-[12px] text-muted">{t("full")}</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
