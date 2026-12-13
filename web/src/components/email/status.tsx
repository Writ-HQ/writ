import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";
import type { MailingStatus } from "@/lib/email/email";

const tone: Record<MailingStatus, string> = {
  draft: "bg-ink/[0.05] text-ink/60",
  scheduled: "bg-accent-soft text-accent-deep",
  in_review: "bg-warning/10 text-warning",
  testing: "bg-accent-soft text-accent-deep",
  sending: "bg-accent-soft text-accent-deep",
  sent: "bg-good/10 text-good",
  cancelled: "bg-warning/10 text-warning",
};

export function MailingStatusBadge({ status }: { status: MailingStatus }) {
  const t = useTranslations("App.email.status");
  return <span className={cn("inline-block rounded-full px-2 py-0.5 text-[13.5px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}
