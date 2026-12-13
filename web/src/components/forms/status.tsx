import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";
import type { SignupFormStatus } from "@/lib/forms/forms";

const tone: Record<SignupFormStatus, string> = {
  open: "bg-good/10 text-good",
  closed: "bg-ink/[0.05] text-ink/60",
};

/** Whether a form takes new signups. */
export function FormStatusBadge({ status }: { status: SignupFormStatus }) {
  const t = useTranslations("App.forms.status");
  return <span className={cn("inline-block rounded-full px-2 py-0.5 text-[13.5px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}
