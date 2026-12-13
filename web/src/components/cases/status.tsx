import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";
import type { CaseStatus } from "@/lib/cases/cases";

const tone: Record<CaseStatus, string> = {
  open: "bg-accent-soft text-accent-deep",
  waiting: "bg-warning/10 text-warning",
  closed: "bg-ink/[0.05] text-ink/60",
};

export function StatusBadge({ status }: { status: CaseStatus }) {
  const t = useTranslations("App.cases.status");
  return <span className={cn("inline-block rounded-full px-2 py-0.5 text-[13.5px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}

/** The mark of a case that needs attention: overdue, or quiet for 14 days. */
export function AttentionDot({ label }: { label: string }) {
  return <span role="img" aria-label={label} title={label} className="inline-block size-2 shrink-0 rounded-full bg-warning" />;
}
