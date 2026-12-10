import { useTranslations } from "next-intl";

import { signupOpen } from "@/lib/flags";

/**
 * Where the landing page's main buttons go, and what they say: the
 * waitlist, in the section's own words, until sign-up opens; then
 * "Start free trial" and /signup (src/lib/flags.ts, decision 0067).
 */
export function useStart(waitlistLabel: string): { href: string; label: string } {
  const t = useTranslations("Landing");
  return signupOpen ? { href: "/signup", label: t("startTrial") } : { href: "/waitlist", label: waitlistLabel };
}
