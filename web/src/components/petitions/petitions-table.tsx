"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { petitionTitle, progress, type Petition, type PetitionStatus } from "@/lib/petitions/petitions";

/** A petition's status as a small pill. */
export function PetitionPill({ status }: { status: PetitionStatus }) {
  const t = useTranslations("App.petitions.status");
  const tone: Record<PetitionStatus, string> = {
    draft: "bg-panel text-muted",
    open: "bg-good/10 text-good",
    closed: "bg-accent-soft text-accent-deep",
  };
  return <span className={cn("inline-flex h-[22px] items-center rounded-full px-2 text-[12px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}

/** Signatures, against the goal when there is one. */
export function useCount() {
  const t = useTranslations("App.petitions");
  const format = useFormatter();
  return (p: Pick<Petition, "signatures" | "goal">) => {
    const signed = format.number(p.signatures);
    return p.goal === null ? t("count", { count: p.signatures, signed }) : t("countOfGoal", { signed, goal: format.number(p.goal), percent: progress(p.signatures, p.goal) ?? 0 });
  };
}

/** Petitions: their title, status, signatures and when they close. Each opens its own page. */
export function PetitionsTable({ petitions, timeZone }: { petitions: Petition[]; timeZone: string }) {
  const t = useTranslations("App.petitions.table");
  const locale = useLocale();
  const format = useFormatter();
  const count = useCount();
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-left text-[13.5px]" aria-label={t("label")}>
        <thead className="text-[12.5px] text-muted">
          <tr className="border-b border-line">
            <th scope="col" className="py-2 pr-4 font-medium">{t("petition")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("status")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("signatures")}</th>
            <th scope="col" className="py-2 font-medium">{t("closes")}</th>
          </tr>
        </thead>
        <tbody>
          {petitions.map((p) => (
            <tr key={p.id} className="border-b border-line/70 last:border-0">
              <td className="py-2.5 pr-4">
                <Link href={`/app/petitions/${p.id}`} className="font-medium underline-offset-2 hover:underline">
                  {petitionTitle(p, locale)}
                </Link>
              </td>
              <td className="py-2.5 pr-4">
                <PetitionPill status={p.status} />
              </td>
              <td className="py-2.5 pr-4 whitespace-nowrap tabular-nums">{count(p)}</td>
              <td className="py-2.5 whitespace-nowrap text-ink/80">
                {p.closes_at ? format.dateTime(new Date(p.closes_at), { dateStyle: "medium", timeStyle: "short", timeZone }) : "—"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
