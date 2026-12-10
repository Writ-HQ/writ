import { useTranslations } from "next-intl";

import { cn } from "@/lib/cn";
import { abuseEmail } from "@/lib/flags";

/**
 * How to report abuse of Writ, or nothing until ABUSE_EMAIL is set
 * (src/lib/flags.ts, decision 0067).
 */
export function AbuseContact({ className, linkClassName }: { className?: string; linkClassName?: string }) {
  const t = useTranslations("Legal.abuse");
  if (!abuseEmail) return null;
  return (
    <p className={className}>
      {t.rich("body", {
        email: () => (
          <a href={`mailto:${abuseEmail}`} className={cn("font-medium underline underline-offset-4", linkClassName)}>
            {abuseEmail}
          </a>
        ),
      })}
    </p>
  );
}

/** The footer's short link to the same address, or nothing. */
export function AbuseLink({ className }: { className?: string }) {
  const t = useTranslations("Legal.abuse");
  if (!abuseEmail) return null;
  return (
    <a href={`mailto:${abuseEmail}`} className={className}>
      {t("link")}
    </a>
  );
}
