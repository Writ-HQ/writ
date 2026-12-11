import { useTranslations } from "next-intl";

/** Where the public pages' main buttons go, and what they say: "Sign up" and /signup. */
export function useStart(): { href: string; label: string } {
  const t = useTranslations("Landing");
  return { href: "/signup", label: t("signUp") };
}
